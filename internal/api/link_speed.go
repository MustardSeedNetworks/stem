// SPDX-License-Identifier: BUSL-1.1

package api

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"math"
	"net"
	"net/http"
	"net/netip"
	"sync"
	"time"

	"github.com/MustardSeedNetworks/roots/pkg/apierr"

	"github.com/MustardSeedNetworks/stem/internal/i18n"
	"github.com/MustardSeedNetworks/stem/internal/linkspeed"
	"github.com/MustardSeedNetworks/stem/internal/logging"
	"github.com/MustardSeedNetworks/stem/internal/netif"
	"github.com/MustardSeedNetworks/stem/internal/refsession"
	"github.com/MustardSeedNetworks/stem/internal/services/certify"
	"github.com/MustardSeedNetworks/stem/internal/services/measure"
	"github.com/MustardSeedNetworks/stem/internal/services/modtypes"
	"github.com/MustardSeedNetworks/stem/internal/services/servicetest"
	"github.com/MustardSeedNetworks/stem/internal/services/trafficgen"
	"github.com/MustardSeedNetworks/stem/internal/storedfile"
	"github.com/MustardSeedNetworks/stem/internal/vlantags"
)

// linkCheckEvery is how often a run looks whether its link is still as fast.
const linkCheckEvery = time.Second

// errLinkSpeed is behind every refusal of a run for its link's speed: it is not known,
// or a rate is above it.
var errLinkSpeed = errors.New("the link's speed does not allow this run")

// isLinkSpeedRefusal reports whether err is such a refusal.
func isLinkSpeedRefusal(err error) bool { return errors.Is(err, errLinkSpeed) }

// InterfaceSpeedRequest is the body of POST /api/v1/interfaces/speed.
type InterfaceSpeedRequest struct {
	Name string `json:"name"`
	// Mbps is the speed to test against, or 0 to go by what the driver reports.
	Mbps float64 `json:"mbps"`
}

// handleInterfaceSpeed records the speed an operator enters for an interface.
func (s *Server) handleInterfaceSpeed(w http.ResponseWriter, r *http.Request) {
	var req InterfaceSpeedRequest
	if !decodeJSONStrict(w, r, &req, maxApprovalBodySize) {
		return
	}
	if err := checkInterfaceExists(req.Name); err != nil {
		writeError(w, r, err)
		return
	}
	link := s.link(req.Name)
	if link.Down && req.Mbps != 0 {
		// An unplugged port is silent too, and an entry made then would count each time
		// its cable is out.
		writeError(w, r, unknownSpeed(req.Name, false))
		return
	}
	if link.Mbps > 0 && req.Mbps > link.Mbps {
		writeError(w, r, apierr.Invalid("mbps",
			fmt.Sprintf("Interface %s carries %g Mbps, and an entry cannot raise that.", req.Name, link.Mbps)+
				linkspeed.Of(link, linkspeed.Entry{}).Why(),
			"Enter the speed of the path when it is slower than the link, or clear the entry."))
		return
	}
	entry := linkspeed.Entry{Mbps: req.Mbps, Reported: link.Mbps, Card: link.Card}
	err := s.linkSpeeds.Enter(req.Name, entry)
	if errors.Is(err, linkspeed.ErrOutOfRange) {
		writeError(w, r, apierr.Invalid("mbps", fmt.Sprintf("No link runs at %g Mbps.", req.Mbps),
			"Enter a speed from 1 to 800000 Mbps, or 0 to clear the entry."))
		return
	}
	if err != nil {
		writeError(w, r, storageError(err, "The link speed"))
		return
	}
	logging.Info("Link speed changed",
		"event", "interface.speed_changed", "user", s.startedBy(r).account,
		"interface", req.Name, "mbps", req.Mbps, "reported_mbps", link.Mbps,
		"client_ip", logging.SecurityClientIP(r, s.trustedProxies))
	apierr.WriteJSON(w, r, logging.Get(), http.StatusOK, linkspeed.Of(link, entry))
}

// addLinkSpeeds puts into ifaces the speed that tests on each one pace against. The
// interfaces are worth showing without the entries too.
func (s *Server) addLinkSpeeds(ifaces []netif.InterfaceInfo) {
	entered, err := s.linkSpeeds.All()
	if err != nil {
		logging.Error("the entered link speeds cannot be read", "error", err)
	}
	for i := range ifaces {
		if speed := linkspeed.Of(s.link(ifaces[i].Name), entered[ifaces[i].Name]); speed.Mbps > 0 {
			ifaces[i].LinkSpeed = &speed
		}
	}
}

// linkSpeed is the speed a test on iface paces against. Without one there is no
// saying whether a rate fits, or what a percentage is of, so it is an error.
func (s *Server) linkSpeed(iface string) (linkspeed.Speed, error) {
	entered, err := s.linkSpeeds.All()
	if storedfile.Refused(err) {
		return linkspeed.Speed{}, apierr.Wrap(err, apierr.Precondition,
			"Stem cannot use the file with the link speeds entered on this computer: "+
				"it is damaged, or a later version of Stem wrote it.",
			"On the interface, enter the speed of the link or clear it. "+
				"Stem then starts a new file and keeps the old one under another name.").WithField("interface")
	}
	if err != nil {
		return linkspeed.Speed{}, apierr.Wrap(err, apierr.Internal,
			"The link speeds entered on this computer could not be read.",
			"Check the service log (`stem logs`) for the cause, then start again.")
	}
	link := s.linkOrLast(iface)
	speed := linkspeed.Of(link, entered[iface])
	if speed.Mbps == 0 {
		if link.Down && s.vlanTags.LinkReturns(iface) > 0 {
			return speed, linkReturning(iface)
		}
		return speed, unknownSpeed(iface, !link.Down)
	}
	return speed, nil
}

// linkOrLast is iface's link, or what it was while its card brings it back from a restart that
// Stem caused. What starts then waits for it.
func (s *Server) linkOrLast(iface string) linkspeed.Link {
	link := s.link(iface)
	if !link.Down {
		s.lastLinks.Store(iface, link)
		return link
	}
	if last, ok := s.lastLinks.Load(iface); ok && s.vlanTags.LinkReturns(iface) > 0 {
		if known, isLink := last.(linkspeed.Link); isLink {
			return known
		}
	}
	return link
}

// linkReturning refuses to test on iface, whose speed nobody read before its card restarted
// the link. Nobody has to connect anything.
func linkReturning(iface string) error {
	return apierr.Invalid("linkSpeed",
		fmt.Sprintf("The link of interface %s is coming back: Stem changed a setting of its card.", iface),
		"Start again in a few seconds.",
	).WithCause(errLinkSpeed)
}

// unknownSpeed refuses to test on iface, whose speed nobody gave. A port without a cable
// reports none either, and entering a speed does not help there.
func unknownSpeed(iface string, link bool) error {
	if !link {
		return apierr.Invalid(
			"linkSpeed",
			fmt.Sprintf("Interface %s has no link, so Stem cannot test it.", iface),
			"Connect its cable and check that the other end is on, then start again.",
		).WithCause(errLinkSpeed)
	}
	return apierr.Invalid(
		"linkSpeed",
		fmt.Sprintf("Interface %s does not say how fast its link is, so Stem cannot test it.", iface),
		fmt.Sprintf(
			"Enter its speed beside the interface in the web UI, or run `stem interface speed %s 1000` for "+
				"1000 Mbps, then start again. Many virtual machines do not report one.",
			iface,
		),
	).WithCause(errLinkSpeed)
}

// sessionLinkMbps is how fast the link that a paired session's test arrives on is, or
// 0 when that is not known. Broadcast frames arrive where the reflector listens, and
// TCP connections where the session itself does.
func (s *Server) sessionLinkMbps(session *refsession.Session) float64 {
	s.statsMu.RLock()
	name := ""
	if s.reflectorExec != nil {
		name = s.reflectorExec.Dataplane().Interface()
	}
	s.statsMu.RUnlock()
	if session.Request.Test == refsession.TestTCP {
		name = interfaceWith(session.Local())
	}
	speed, err := s.linkSpeed(name)
	if err != nil {
		return 0
	}
	return speed.Mbps
}

// interfaceWith is the name of the interface that has address, or "".
func interfaceWith(address netip.Addr) string {
	ifaces, err := net.Interfaces()
	if err != nil {
		return ""
	}
	for _, iface := range ifaces {
		addresses, addrErr := iface.Addrs()
		if addrErr != nil {
			continue
		}
		for _, one := range addresses {
			if network, ok := one.(*net.IPNet); ok {
				if ip, valid := netip.AddrFromSlice(network.IP); valid && ip.Unmap() == address {
					return iface.Name
				}
			}
		}
	}
	return ""
}

// checkLoads refuses a run that would offer more than its link carries at any of
// its frame sizes, defaults included, before anything is sent.
func checkLoads(steps []RunPlanStep, iface string, link linkspeed.Speed) error {
	plan := &runPlan{Link: link}
	for _, step := range steps {
		if step.Module == moduleReflector {
			continue
		}
		for _, run := range stepExecutions(step) {
			cfg := plan.moduleConfig(iface, step, run)
			load, ok := offeredLoad(step.TestType, cfg)
			if !ok {
				continue
			}
			if err := checkLoad(load, link, float64(cfg.LinkBps)/bitsPerMegabit); err != nil {
				return err
			}
		}
	}
	return nil
}

// settleRates writes the rate of each step that leaves it to Stem, so that the run's
// record and its report hold what was sent. It is the one rate that fits every frame
// size of the step, as on the page. A plan that waits for its time keeps it open: the
// link may be another one by then.
func settleRates(steps []RunPlanStep, iface string, link linkspeed.Speed) {
	// So that a rate of exactly some hundredths stays that.
	const hundredths, rounding = 100, 1e-9
	plan := &runPlan{Link: link}
	for i, step := range steps {
		rate, open := openRate(step)
		if !open {
			continue
		}
		lowest := math.Inf(1)
		for _, run := range stepExecutions(step) {
			lowest = min(lowest, rate(plan.moduleConfig(iface, step, run)))
		}
		lowest = math.Floor(lowest*hundredths*(1+rounding)) / hundredths
		config := TestConfig{}
		if step.Config != nil {
			config = *step.Config
		}
		if isPathCheckTest(step.TestType) {
			path := valueOf(config.PathCheck)
			path.TargetRateMbps = &lowest
			config.PathCheck = &path
		} else {
			service := valueOf(config.Y1564)
			service.CIR = lowest
			config.Y1564 = &service
		}
		steps[i].Config = &config
	}
}

// openRate is how to work out the rate of a step that leaves it to Stem.
func openRate(step RunPlanStep) (func(*modtypes.TestConfig) float64, bool) {
	config := valueOf(step.Config)
	switch {
	case IsServiceActivationTest(step.TestType):
		return servicetest.DefaultCIR, valueOf(config.Y1564).CIR == 0
	case isPathCheckTest(step.TestType) && modtypes.UsesSetting(step.TestType, "targetRateMbps"):
		return certify.DefaultTargetRate, valueOf(config.PathCheck).TargetRateMbps == nil
	default:
		return nil, false
	}
}

func valueOf[T any](p *T) T {
	var zero T
	if p == nil {
		return zero
	}
	return *p
}

// offeredLoad is the load a step's settings or their defaults ask for. The tests
// that are not here search or sweep up to the link's own speed and no further.
func offeredLoad(testType string, cfg *modtypes.TestConfig) (modtypes.Load, bool) {
	switch {
	case IsServiceActivationTest(testType):
		return servicetest.Load(testType, cfg), true
	case testType == certify.TestTCPThroughput || testType == certify.TestTwoWay || isPathCheckTest(testType):
		return certify.Load(testType, cfg)
	case isProbeTest(testType):
		return measure.Load(cfg), true
	case isTrafficGenTest(testType):
		return trafficgen.Load(cfg), true
	default:
		return modtypes.Load{}, false
	}
}

// checkLoad refuses load when it is above carried, what link has left for these frames.
func checkLoad(load modtypes.Load, link linkspeed.Speed, carried float64) error {
	// So that a rate of exactly what the link carries passes, whichever way it was
	// worked out.
	const rounding = 1e-9
	highest := carried / load.WireShare
	if load.Mbps <= highest*(1+rounding) {
		return nil
	}
	carries := fmt.Sprintf("%s Mbps", roundedDown(highest))
	if load.Frames != "" {
		carries += " with " + load.Frames
	}
	return apierr.Invalid(
		load.Field,
		fmt.Sprintf(
			"%s is %.7g Mbps, and a %g Mbps link carries at most %s.",
			load.Name,
			load.Mbps,
			link.Mbps,
			carries,
		)+link.Why(),
		cmp.Or(load.Hint, "Lower the rate, or use larger frames: each frame also takes 20 bytes of preamble and gap."),
	).WithCause(errLinkSpeed)
}

func roundedDown(mbps float64) string {
	const hundredths = 100
	return fmt.Sprintf("%.2f", math.Floor(mbps*hundredths)/hundredths)
}

// errLinkFell ends a run whose link became slower than the speed it paces against.
var errLinkFell = errors.New("the link speed fell")

// fellTo ends a run whose link went from what it paced against to mbps.
func fellTo(from linkspeed.Speed, mbps float64) error {
	return fmt.Errorf("%w: %w", errLinkFell, &failureError{
		failure: i18n.LinkFellTo(from.Mbps, mbps),
		cause:   fmt.Sprintf("from %g to %g Mbps during the run", from.Mbps, mbps),
	})
}

// linkIsBack waits for iface's link if Stem restarted it. waits may be nil.
func (s *Server) linkIsBack(ctx context.Context, iface string, waits func(waiting bool)) error {
	told := false
	err := s.vlanTags.WaitForLink(ctx, iface, func() {
		if waits != nil {
			told = true
			waits(true)
		}
	})
	if told {
		waits(false)
	}
	return err
}

// stillAsFast reads the link again before anything more is sent on it, and ends the run
// when it carries less than the run paces against.
func (s *Server) stillAsFast(iface string, paced linkspeed.Speed) error {
	now, err := s.linkSpeed(iface)
	if err != nil {
		return fmt.Errorf("%w: %w", errLinkFell, err)
	}
	if now.Mbps < paced.Mbps {
		return fellTo(paced, now.Mbps)
	}
	return nil
}

// checkedCard reads the port's speed again whenever its link is back. A test's own packet path
// may have restarted it, and it may come back slower than what the test paces against.
type checkedCard struct {
	*vlantags.Hold

	stillAsFast func(iface string) error
}

func (c checkedCard) WaitForLink(ctx context.Context, iface string, waits func()) error {
	if err := c.Hold.WaitForLink(ctx, iface, waits); err != nil {
		return err
	}
	return c.stillAsFast(iface)
}

// unjudged takes every verdict and every mark out of response: its figures are of two different links,
// or of part of what was asked for, and nothing in them says from which a failure is.
func unjudged(response *TestResultResponse, message string) {
	response.LinkFell = true
	response.Verdict, response.Error, response.Message, response.Why = modtypes.VerdictInconclusive, "", message, nil
	takeMarks(response, modtypes.LinkSlower)
	if rows, ok := response.Data.([]FrameSizeResult); ok {
		for i := range rows {
			rows[i].Verdict, rows[i].Reason = modtypes.VerdictInconclusive, message
		}
	}
}

// takeMarks leaves no limit of response judged, at any frame size.
func takeMarks(response *TestResultResponse, reason modtypes.MarkReason) {
	modtypes.TakeMarks(response.Data, reason)
	response.VLAN.TakeMark(reason)
	response.DSCP.TakeMark(reason)
	if rows, ok := response.Data.([]FrameSizeResult); ok {
		for _, row := range rows {
			modtypes.TakeMarks(row.Data, reason)
			row.VLAN.TakeMark(reason)
			row.DSCP.TakeMark(reason)
		}
	}
}

// linkWatch is the lowest speed a link reported since the watch began.
type linkWatch struct {
	stop   func()
	done   chan struct{}
	lowest float64
	paced  linkspeed.Speed
}

// watchLink looks at iface's link until it is asked for its finding. Each time it is
// slower than what the test paces against, it calls cancel: the test may be between two
// executions the first time.
func (s *Server) watchLink(iface string, every time.Duration, paced linkspeed.Speed, cancel func()) *linkWatch {
	stopped := make(chan struct{})
	w := &linkWatch{stop: sync.OnceFunc(func() { close(stopped) }), done: make(chan struct{}), paced: paced}
	look := func() {
		// A link that is down reports nothing. That is for the test to notice.
		now := s.link(iface).Mbps
		if now == 0 {
			return
		}
		if w.lowest == 0 || now < w.lowest {
			w.lowest = now
		}
		if now < paced.Mbps {
			cancel()
		}
	}
	go func() {
		defer close(w.done)
		ticker := time.NewTicker(every)
		defer ticker.Stop()
		for {
			look()
			select {
			case <-ticker.C:
			case <-stopped:
				look()
				return
			}
		}
	}()
	return w
}

// finding ends the watch and is an errLinkFell if the link fell below what the test
// paced against.
func (w *linkWatch) finding() error {
	w.stop()
	<-w.done
	if w.lowest == 0 || w.lowest >= w.paced.Mbps {
		return nil
	}
	return fellTo(w.paced, w.lowest)
}
