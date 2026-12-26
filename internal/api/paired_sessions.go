// SPDX-License-Identifier: BUSL-1.1

package api

import (
	"math"
	"net"
	"sync"
	"time"

	"github.com/MustardSeedNetworks/stem/internal/logging"
	"github.com/MustardSeedNetworks/stem/internal/netif"
	reflectorDP "github.com/MustardSeedNetworks/stem/internal/reflector/dataplane"
	"github.com/MustardSeedNetworks/stem/internal/refsession"
)

// broadcaster is the running reflector, as far as a paired session needs it.
type broadcaster interface {
	IsRunning() bool
	GetStats() reflectorDP.Stats
	AnswerBroadcasts(key [16]byte, peer net.HardwareAddr, lasts time.Duration) error
	StopBroadcasts() error
}

// pairedSessions holds the reflector to what each session asked for: its
// broadcast frames are answered while it lasts, up to the rate it agreed. The
// session server runs one session at a time.
type pairedSessions struct {
	sessionLog

	// reflector is nil while none has been started.
	reflector func() broadcaster
	// linkMbps is how fast the link that a session's test runs on is here, or 0.
	linkMbps func(*refsession.Session) float64
	// twoWay is nil where this computer cannot send a stream of its own.
	twoWay *twoWaySessions
	// halt stops the reflector.
	halt func()
	// every is how often the bytes sent are checked.
	every time.Duration

	mu        sync.Mutex
	answering broadcaster
	last      uint64
}

func (p *pairedSessions) prepare(session *refsession.Session) *refsession.RefusedError {
	if p.twoWay != nil {
		if refused := p.twoWay.ready(session.Request.Test); refused != nil {
			return refused
		}
	}
	if session.Request.Test != refsession.TestBroadcast {
		fits := p.fitsLink
		if session.Request.Test == refsession.TestTwoWay {
			fits = p.twoWay.fits
		}
		refused := fits(session)
		if refused == nil {
			go p.watch(session, func() bool { return true }) // Whoever sends counts it.
		}
		return refused
	}
	reflector := p.reflector()
	if reflector == nil || !reflector.IsRunning() {
		return &refsession.RefusedError{Reason: refsession.ReasonIdle}
	}
	if refused := p.fitsLink(session); refused != nil {
		return refused
	}
	last := reflector.GetStats().BroadcastBytes
	if err := reflector.AnswerBroadcasts(session.Key, session.Request.MAC, time.Until(session.Ends)); err != nil {
		logging.Error("The reflector could not answer a paired session", "event", "reflector.session.failed",
			"client_ip", session.Peer.String(), "error", err)
		return &refsession.RefusedError{Reason: refsession.ReasonIdle}
	}
	p.mu.Lock()
	p.answering, p.last = reflector, last
	p.mu.Unlock()
	go p.watch(session, func() bool { return p.count(session) })
	return nil
}

// watch ends a session that has been sent more than it agreed, or whose
// reflector stopped. count brings session.Sent up to date, and is false for one that did.
func (p *pairedSessions) watch(session *refsession.Session, count func() bool) {
	allowed := newAllowance(session)
	ticker := time.NewTicker(p.every)
	defer ticker.Stop()
	for {
		select {
		case <-session.Done():
			return
		case <-ticker.C:
		}
		if !count() {
			session.End(refsession.ReasonIdle)
			return
		}
		if !allowed.covers(session.Sent.Load(), time.Now()) {
			session.End(refsession.ReasonExceeded)
			return
		}
	}
}

// allowance is how many bytes a session may still be sent: what its rate comes to, and one
// second more, since a rate has no meaning over an instant.
type allowance struct {
	perSecond, left float64
	// saves is the most that a pause can save up.
	saves float64
	sent  uint64
	at    time.Time
}

func newAllowance(session *refsession.Session) *allowance {
	const bytesPerMegabit = 1e6 / bitsPerByte
	perSecond := session.Request.RateMbps * bytesPerMegabit
	saves := perSecond
	if session.Request.Test == refsession.TestBroadcast {
		// The reflector answers what arrives, and the path may hold that up and let it go at once.
		saves = math.Inf(1)
	}
	return &allowance{perSecond: perSecond, left: perSecond, saves: saves, at: session.Started}
}

// covers is whether all of sent, the session's bytes by now, was allowed.
func (a *allowance) covers(sent uint64, now time.Time) bool {
	a.left = min(a.left, a.saves) + a.perSecond*now.Sub(a.at).Seconds() - float64(sent-a.sent)
	a.sent, a.at = sent, now
	return a.left >= 0
}

// count adds what the reflector sent since the last look, and says whether it
// still runs.
func (p *pairedSessions) count(session *refsession.Session) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.answering == nil {
		return false
	}
	now := p.answering.GetStats().BroadcastBytes
	if now < p.last { // the operator cleared the counters
		p.last = 0
	}
	session.Sent.Add(now - p.last)
	session.Received.Add(now - p.last) // each answer is the frame it answers
	p.last = now
	return p.answering.IsRunning()
}

// SessionEnded stops the answers before the next session can start. A reflector that
// cannot be told to stop answering is stopped itself.
func (p *pairedSessions) SessionEnded(session *refsession.Session, why refsession.Reason) {
	session.Ending("ending the answers to broadcast frames")
	p.count(session)
	p.mu.Lock()
	reflector := p.answering
	p.answering = nil
	p.mu.Unlock()
	if reflector != nil {
		if err := reflector.StopBroadcasts(); err != nil && reflector.IsRunning() {
			logging.Error("The reflector was stopped: it could not end the answers to a paired session",
				"event", "reflector.session.failed", "client_ip", session.Peer.String(), "error", err)
			session.Ending("stopping the reflector")
			p.halt()
		}
	}
	if p.twoWay != nil && p.twoWay.takeHalt() {
		session.Ending("stopping the reflector")
		p.halt()
	}
	p.sessionLog.SessionEnded(session, why)
}

// runningReflector is the reflector that paired sessions use.
func (s *Server) runningReflector() broadcaster {
	s.statsMu.RLock()
	defer s.statsMu.RUnlock()
	if s.reflectorExec == nil || s.reflectorExec.Dataplane() == nil {
		return nil
	}
	return s.reflectorExec.Dataplane()
}

// reflectorState is what a paired test master is told before it tests this reflector.
func (s *Server) reflectorState() refsession.State {
	s.statsMu.RLock()
	exec := s.reflectorExec
	s.statsMu.RUnlock()
	if exec == nil || exec.Dataplane() == nil || !exec.Dataplane().IsRunning() {
		return refsession.State{}
	}
	// Read after that: a start sets them before the reflector runs.
	s.statsMu.RLock()
	run := s.reflectorRun
	s.statsMu.RUnlock()
	state := runningState(run)
	iface := exec.Dataplane().Interface()
	state.KeepsTags, state.KeepsDSCP = netif.KeepsTags(iface), true
	if speed, err := s.linkSpeed(iface); err == nil {
		state.LinkMbps = speed.Mbps
	}
	return state
}

// runningState is the state of a reflector that runs with the settings of run.
func runningState(run ReflectorConfig) refsession.State {
	applied := reflectorStartConfig(run)
	state := refsession.State{
		Running: true, Profile: run.Profile, Filter: *applied.SignatureFilter, Port: *applied.Port,
	}
	if applied.OUI != nil {
		state.OUI = *applied.OUI
	}
	return state
}

// haltReflector stops the reflector as the operator would.
func (s *Server) haltReflector() {
	s.reflectorMu.Lock()
	defer s.reflectorMu.Unlock()
	s.statsMu.RLock()
	exec := s.reflectorExec
	s.statsMu.RUnlock()
	if exec == nil || !exec.IsRunning() {
		return
	}
	s.stopRunning(exec)
}

// fitsLink refuses a session at more than this end's link carries: the slower of the
// two links is what the path can do.
func (p *pairedSessions) fitsLink(session *refsession.Session) *refsession.RefusedError {
	switch link := p.linkMbps(session); {
	case link == 0:
		return &refsession.RefusedError{Reason: refsession.ReasonLinkUnknown}
	case session.Request.RateMbps > link:
		return &refsession.RefusedError{Reason: refsession.ReasonLink, Limit: link}
	default:
		return nil
	}
}
