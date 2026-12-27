// SPDX-License-Identifier: BUSL-1.1

package main

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"syscall"

	"golang.org/x/text/language"

	"github.com/MustardSeedNetworks/roots/pkg/apierr"

	"github.com/MustardSeedNetworks/stem/internal/api"
	"github.com/MustardSeedNetworks/stem/internal/daemonclient"
	"github.com/MustardSeedNetworks/stem/internal/daemonconn"
	"github.com/MustardSeedNetworks/stem/internal/logging"
	"github.com/MustardSeedNetworks/stem/internal/services"
	"github.com/MustardSeedNetworks/stem/internal/services/certify"
	"github.com/MustardSeedNetworks/stem/internal/services/modtypes"
	"github.com/MustardSeedNetworks/stem/internal/version"
)

// testCmdFlags holds parsed command line flags for test command.
type testCmdFlags struct {
	iface      string
	peer       string
	peerPort   uint16
	testTypes  string
	duration   int
	frameSizes string
	// frameSizesSet is true only when the operator typed --frame-sizes, so a
	// test with its own default size is not handed the RFC 2544 ladder.
	frameSizesSet bool
	frameMix      []modtypes.FrameMixEntry // IMIX/EMIX run after the sizes; nil for none
	resolution    float64
	maxLoss       float64
	warmup        int
	trials        int
	cir           float64
	eir           float64
	policing      bool
	fdThreshold   float64
	fdvThreshold  float64
	flrThreshold  float64
	twoWay        api.TwoWayTestConfig
	marks         api.MarkSettings
	jsonOutput    bool
	csvOutput     bool
}

// validateTestTypesList validates a list of test types.
func validateTestTypesList(tests []string) bool {
	for _, t := range tests {
		if mod := services.GetModuleForTest(t); mod == nil {
			_, _ = fmt.Fprintf(
				os.Stderr,
				"Error: unknown test type %q\nNext step: run `stem list-tests` for the test types, then pass one with -t\n",
				t,
			)
			return false
		}
	}
	return true
}

// printTestConfiguration prints the test configuration.
func printTestConfiguration(
	w io.Writer,
	iface, testTypes, frameSizes string,
	duration int,
	resolution, maxLoss float64,
	warmup int,
) {
	_, _ = fmt.Fprintf(w, "%s %s - Network Testing\n", ProductName, version.GetVersion())
	_, _ = fmt.Fprintln(w, strings.Repeat("=", bannerWidth))
	_, _ = fmt.Fprintf(w, "Interface:    %s\n", iface)
	_, _ = fmt.Fprintf(w, "Tests:        %s\n", testTypes)
	_, _ = fmt.Fprintf(w, "Duration:     %d seconds\n", duration)
	_, _ = fmt.Fprintf(w, "Frame sizes:  %s\n", frameSizes)
	_, _ = fmt.Fprintf(w, "Resolution:   %.2f%%\n", resolution)
	_, _ = fmt.Fprintf(w, "Max loss:     %.2f%%\n", maxLoss)
	_, _ = fmt.Fprintf(w, "Warmup:       %d seconds\n", warmup)
	_, _ = fmt.Fprintln(w, strings.Repeat("=", bannerWidth))
}

// parseTestFlags parses test command flags and returns the parsed values.
func parseTestFlags(args []string) (*testCmdFlags, error) {
	fs := flag.NewFlagSet(subTest, flag.ContinueOnError)

	// Basic options.
	iface := fs.String("interface", "", "Network interface")
	fs.StringVar(iface, "i", "", "Network interface (shorthand)")
	peer := fs.String("peer", "", "Reflector host or IPv4 address to test through (required)")
	peerPort := uint16(defaultPeerPort)
	fs.Func("peer-port", "Reflector UDP port", func(value string) error {
		parsed, err := strconv.ParseUint(value, 10, 16)
		if err != nil {
			return fmt.Errorf("invalid reflector UDP port: %w", err)
		}
		peerPort = uint16(parsed)
		return nil
	})
	testTypes := fs.String("type", testTypeThroughput, "Test type(s), comma-separated")
	fs.StringVar(testTypes, "t", testTypeThroughput, "Test type (shorthand)")
	duration := fs.Int("duration", defaultTestDuration, "Test duration in seconds")
	fs.IntVar(duration, "d", defaultTestDuration, "Test duration (shorthand)")
	frameSizes := fs.String("frame-sizes", defaultFrameSizes, "Frame sizes; with --vlan they count the tag")
	imix := fs.String(
		"imix",
		imixNone,
		"Mixed-size stream after the frame sizes: simple (64:7,570:4,1518:1) or SIZE:WEIGHT,... (Y.1564 EMIX sizes >= 70)",
	)

	// Advanced options.
	resolution := fs.Float64("resolution", defaultResolution, "Binary search resolution %")
	maxLoss := fs.Float64("max-loss", defaultMaxLoss, "Maximum acceptable loss %")
	warmup := fs.Int("warmup", defaultWarmup, "Warmup period in seconds")
	trials := fs.Int("trials", defaultTrials, "Number of trials, for rfc2544_back_to_back and rfc2544_system_recovery")

	// Y.1564 options.
	cir := fs.Float64("cir", 0, "Committed Information Rate (Mbps); 100, or less on a slow link, when left out")
	eir := fs.Float64("eir", 0, "Excess Information Rate (Mbps), for y1564_config and y1564")
	policing := fs.Bool("policing", false, "Check that a policer caps the service, for y1564_config and y1564")
	fdThreshold := fs.Float64("fd-threshold", defaultFDThreshold, "Mean round-trip delay limit (ms)")
	fdvThreshold := fs.Float64(
		"fdv-threshold",
		defaultFDVThreshold,
		"Round-trip Y.1564 FDV / MEF FDR limit (ms)",
	)
	flrThreshold := fs.Float64(
		"flr-threshold",
		defaultFLRThreshold,
		"Frame Loss Rate threshold (%)",
	)

	twoWay := twoWayFlags(fs)
	var marks api.MarkSettings
	markFlags(fs, &marks)

	// Output format.
	jsonOutput := fs.Bool("json", false, "Output results in JSON")
	csvOutput := fs.Bool("csv", false, "Output results in CSV")

	parseErr := fs.Parse(args)
	if parseErr != nil {
		if errors.Is(parseErr, flag.ErrHelp) {
			return nil, parseErr
		}
		return nil, fmt.Errorf("failed to parse test flags: %w", parseErr)
	}

	if err := checkFlagLimits(fs); err != nil {
		return nil, err
	}

	frameMix, mixErr := parseFrameMix(*imix)
	if mixErr != nil {
		return nil, mixErr
	}

	parsed := &testCmdFlags{
		iface:         *iface,
		peer:          *peer,
		peerPort:      peerPort,
		testTypes:     *testTypes,
		duration:      *duration,
		frameSizes:    *frameSizes,
		frameSizesSet: wasGiven(fs, "frame-sizes"),
		frameMix:      frameMix,
		resolution:    *resolution,
		maxLoss:       *maxLoss,
		warmup:        *warmup,
		trials:        *trials,
		cir:           *cir,
		eir:           *eir,
		policing:      *policing,
		fdThreshold:   *fdThreshold,
		fdvThreshold:  *fdvThreshold,
		flrThreshold:  *flrThreshold,
		twoWay:        *twoWay,
		marks:         marks,
		jsonOutput:    *jsonOutput,
		csvOutput:     *csvOutput,
	}
	parsed.makeRoomForTag(*imix)
	return parsed, nil
}

func wasGiven(fs *flag.FlagSet, name string) bool {
	given := false
	fs.Visit(func(f *flag.Flag) { given = given || f.Name == name })
	return given
}

// --imix values: no mixed-size stream, and Simple IMIX.
const (
	imixNone   = "none"
	imixSimple = "simple"
)

// parseFrameMix reads --imix: none, simple, or SIZE:WEIGHT pairs separated by
// commas. The daemon checks the sizes against each test's minimum.
func parseFrameMix(spec string) ([]modtypes.FrameMixEntry, error) {
	switch strings.ToLower(strings.TrimSpace(spec)) {
	case imixNone:
		return nil, nil
	case imixSimple:
		return modtypes.SimpleIMIX(), nil
	}
	var mix []modtypes.FrameMixEntry
	for pair := range strings.SplitSeq(spec, ",") {
		sizeText, weightText, ok := strings.Cut(strings.TrimSpace(pair), ":")
		size, sizeErr := strconv.ParseUint(strings.TrimSpace(sizeText), 10, 32)
		weight, weightErr := strconv.ParseUint(strings.TrimSpace(weightText), 10, 32)
		if !ok || sizeErr != nil || weightErr != nil {
			return nil, fmt.Errorf("--imix %q: %q is not SIZE:WEIGHT\n"+
				"Next step: pass none, simple, or pairs such as --imix 64:7,570:4,1518:1", spec, pair)
		}
		mix = append(mix, modtypes.FrameMixEntry{Size: uint32(size), Weight: uint32(weight)})
	}
	return mix, nil
}

// parseFrameSizes parses comma-separated frame sizes with validation warnings.
func parseFrameSizes(s string) []uint32 {
	parts := strings.Split(s, ",")
	sizes := make([]uint32, 0, len(parts))
	for _, part := range parts {
		trimmed := strings.TrimSpace(part)
		if trimmed == "" {
			continue
		}
		size, err := strconv.Atoi(trimmed)
		if err != nil {
			logging.Warn("invalid frame size ignored", "value", trimmed, "error", err)
			continue
		}
		if size < 64 || size > 9216 {
			logging.Warn("frame size out of range (64-9216), ignored", "value", size)
			continue
		}
		sizes = append(sizes, uint32(size))
	}
	return sizes
}

// buildStartRequest turns parsed flags into the run plan the daemon
// executes. The daemon owns defaults it can see (line rate, interface
// validation); the CLI only forwards what the operator asked for.
func buildStartRequest(
	flags *testCmdFlags,
	tests []string,
	frameSizes []uint32,
	seconds uint32,
) (api.TestStartRequest, error) {
	steps := make([]api.TestStepRequest, 0, len(tests))
	for _, testType := range tests {
		if testType == certify.TestTwoWay && flags.frameSizesSet && len(frameSizes) != 1 {
			return api.TestStartRequest{}, errOneFrameSize
		}
		config := stepConfig(flags, testType, frameSizes, seconds)
		if flags.marks != (api.MarkSettings{}) {
			var marked bool
			if config, marked = config.WithMarks(testType, flags.marks); !marked {
				return api.TestStartRequest{}, fmt.Errorf(
					"%s uses this computer's own TCP, which Stem cannot put on a VLAN or mark with a DSCP value\n"+
						"Next step: leave --vlan and --dscp out. For a VLAN, pass its interface with -i",
					testType,
				)
			}
		}
		steps = append(steps, api.TestStepRequest{TestType: testType, Config: config})
	}
	return api.TestStartRequest{
		Interface: flags.iface,
		Peer:      flags.peer,
		PeerPort:  flags.peerPort,
		Tests:     steps,
	}, nil
}

func checkFlagLimits(fs *flag.FlagSet) error {
	var err error
	fs.Visit(func(f *flag.Flag) { err = cmp.Or(err, checkFlagLimit(f)) })
	return err
}

// checkFlagLimit refuses a number that the daemon would refuse. A 0 has to stop here:
// in a request it is a setting that was left out.
func checkFlagLimit(f *flag.Flag) error {
	var block, setting string
	switch f.Name {
	case "resolution", "warmup", "trials":
		block, setting = "rfc2544", f.Name
	case "max-loss":
		block, setting = "rfc2544", "maxLoss"
	case "cir", "eir":
		block, setting = "y1564", f.Name
	case "fd-threshold":
		block, setting = "y1564", "fdThreshold"
	case "fdv-threshold":
		block, setting = "y1564", "fdvThreshold"
	case "flr-threshold":
		block, setting = "y1564", "flrThreshold"
	case "rate-up":
		block, setting = twoWayBlock, "upMbps"
	case "rate-down":
		block, setting = twoWayBlock, "downMbps"
	case "max-loss-up":
		block, setting = twoWayBlock, "maxLossUpPct"
	case "max-loss-down":
		block, setting = twoWayBlock, "maxLossDownPct"
	default:
		return nil
	}
	limit := modtypes.SettingLimits()[block][setting]
	value, err := strconv.ParseFloat(f.Value.String(), 64)
	if err == nil && limit.Allows(value) {
		return nil
	}
	text, err := limit.Failure("--" + f.Name).Text(language.AmericanEnglish)
	if err != nil {
		return fmt.Errorf("word the limit of --%s: %w", f.Name, err)
	}
	return fmt.Errorf("%s\nNext step: %s", text.Message, text.Hint)
}

// stepConfig is the one config block testType reads, filled from the flags.
// The daemon validates every block a step carries, so a block for another
// standard is not inert: a Y.1564 block holding the RFC 2544 sizes refused the
// default 64-byte throughput run (stem#1412). A test type the flags do not
// configure gets no block, and its module applies its own defaults. The
// RFC 2544 ladder is only that standard's default: Y.1564 takes frame sizes
// only when --frame-sizes was given, since its 70-byte minimum refuses the
// ladder's 64 (D-STEM-115).
func stepConfig(flags *testCmdFlags, testType string, frameSizes []uint32, seconds uint32) *api.TestConfig {
	// The daemon refuses a mix on a test that cannot measure one, so the other
	// tests of a suite run without it rather than fail the whole plan.
	var mix []modtypes.FrameMixEntry
	if modtypes.SupportsFrameMix(testType) {
		mix = flags.frameMix
	}
	switch {
	case api.IsRFC2544Test(testType):
		var trials int
		if api.RepeatsTrials(testType) {
			trials = flags.trials
		}
		return &api.TestConfig{RFC2544: &api.RFC2544TestConfig{
			Duration:   flags.duration,
			FrameSizes: frameSizes,
			Imix:       mix,
			Resolution: flags.resolution,
			MaxLoss:    flags.maxLoss,
			Warmup:     flags.warmup,
			Trials:     trials,
		}}
	case api.IsServiceActivationTest(testType):
		// Each step of the configuration test is short; the performance test is what
		// a long duration is for.
		stepSeconds := seconds
		if modtypes.UsesSetting(testType, "perfTestDuration") {
			stepSeconds = min(seconds, uint32(modtypes.SettingLimits()["y1564"]["configStepDuration"].Max))
		}
		var y1564Sizes []uint32
		if flags.frameSizesSet {
			y1564Sizes = frameSizes
		}
		// Only the configuration test goes above the CIR; the daemon refuses
		// these two on the others.
		var eir float64
		var policing bool
		if testType == testTypeY1564Config || testType == testTypeY1564 {
			eir, policing = flags.eir, flags.policing
		}
		return &api.TestConfig{Y1564: &api.Y1564TestConfig{
			CIR:                flags.cir,
			EIR:                eir,
			Policing:           policing,
			FrameSizes:         y1564Sizes,
			Emix:               mix,
			FDThreshold:        flags.fdThreshold,
			FDVThreshold:       flags.fdvThreshold,
			FLRThreshold:       flags.flrThreshold,
			ConfigStepDuration: stepSeconds,
			PerfTestDuration:   seconds,
		}}
	case testType == certify.TestTwoWay:
		twoWay := flags.twoWay
		twoWay.Duration = seconds
		if flags.frameSizesSet {
			twoWay.FrameSize = frameSizes[0] // buildStartRequest lets no more through.
		}
		return &api.TestConfig{TwoWay: &twoWay}
	default:
		return nil
	}
}

// maxDurationSeconds bounds a single test step at one day. The flag is an
// int, so without a bound the conversion to the wire's uint32 would wrap a
// negative or absurd duration into a plausible-looking one.
const maxDurationSeconds = 86400

// validateDuration refuses a duration the wire format cannot carry
// faithfully and returns the checked value, rather than silently measuring
// something else. The bound and the conversion live together so the
// conversion is provably in range.
func validateDuration(duration int) (uint32, error) {
	if duration <= 0 || duration > maxDurationSeconds {
		return 0, fmt.Errorf("duration must be between 1 and %d seconds, got %d", maxDurationSeconds, duration)
	}
	return uint32(duration), nil
}

// reportNoDaemon explains the one thing that stops the CLI working. There
// is deliberately no standalone fallback: a CLI that quietly opened its own
// dataplane would be the second orchestration path #1166 removes, and it
// would fight the daemon for the interface.
func reportNoDaemon(err error) error {
	var next string
	switch {
	case errors.Is(err, daemonconn.ErrUnreadable):
		next = "This account cannot read the daemon's credential. " + runPrivileged(runtime.GOOS, "stem ...")
	case errors.Is(err, daemonconn.ErrPermissions):
		next = "Another account can read the daemon's credential, so it will not be used. " +
			"Restore it with `chmod 600` and restart the daemon to reissue the token."
	default:
		next = "Tests run in the stem daemon. Start it with " + daemonStartHint(runtime.GOOS) +
			" and try again. Looked in: " + strings.Join(daemonconn.SearchDirs(), ", ")
	}
	_, _ = fmt.Fprintf(os.Stderr, "Error: %v\nNext step: %s\n", err, next)
	return err
}

// runPrivileged says how to run command on goos as an account that may use the
// service's files.
func runPrivileged(goos, command string) string {
	if goos == "windows" {
		return "Run this in a terminal opened as administrator."
	}
	return "Run this as root (`sudo " + command + "`) or as the stem user."
}

// daemonStartHint names the command that starts the daemon under the service
// definition shipped for goos: the systemd unit on Linux, the launchd plist on
// macOS, the Windows service on Windows.
func daemonStartHint(goos string) string {
	switch goos {
	case "darwin":
		return "'sudo launchctl kickstart system/com.stem' (or 'stem web')"
	case "windows":
		return "'stem service start' (or 'stem web')"
	default:
		return "'sudo systemctl start stem' (or 'stem web')"
	}
}

func testCmd(args []string) error {
	flags, err := parseTestFlags(args)
	if err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return reportFailure(err)
	}

	if flags.iface == "" {
		return reportFailure(
			errors.New(
				"--interface is required\nNext step: name the interface to test from, for example `stem test -i eth0 --peer 192.0.2.10 -t rfc2544_throughput`",
			),
		)
	}

	seconds, durErr := validateDuration(flags.duration)
	if durErr != nil {
		return reportFailure(fmt.Errorf("%w\nNext step: pass a duration in seconds within that range with -d", durErr))
	}

	tests := strings.Split(flags.testTypes, ",")
	for i, t := range tests {
		tests[i] = strings.TrimSpace(t)
	}
	if !validateTestTypesList(tests) {
		return errors.New("invalid test types")
	}

	if flags.frameMix != nil && !slices.ContainsFunc(tests, modtypes.SupportsFrameMix) {
		return reportFailure(errors.New(
			"--imix needs a test that measures a mix\nNext step: add rfc2544_throughput, rfc2544_latency or a y1564 test with -t, or drop --imix",
		))
	}

	frameSizeList := parseFrameSizes(flags.frameSizes)
	if len(frameSizeList) == 0 && flags.frameMix == nil {
		return reportFailure(
			errors.New(
				"no valid frame sizes were given\nNext step: pass a comma-separated list of frame sizes in bytes, for example `--frame-sizes 64,512,1518`, or give --imix to measure only the mix",
			),
		)
	}

	// Entitlement is the daemon's answer, not the CLI's. Checking a licence
	// here as well would be a second decision to keep in step — and the old
	// local check started a trial as a side effect of running a test.
	request, err := buildStartRequest(flags, tests, frameSizeList, seconds)
	if err != nil {
		return reportFailure(err)
	}
	client, err := daemonclient.Discover()
	if err != nil {
		return reportNoDaemon(err)
	}

	// With --json or --csv, stdout carries the document and nothing else, so
	// it can be redirected straight into a parser; everything said to the
	// operator goes to stderr.
	info := io.Writer(os.Stdout)
	if flags.jsonOutput || flags.csvOutput {
		info = os.Stderr
	}
	printTestConfiguration(
		info, flags.iface, flags.testTypes, flags.frameSizes,
		flags.duration, flags.resolution, flags.maxLoss, flags.warmup,
	)
	sayHowLongATwoWayTestTakes(info, tests)

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	runID, startErr := client.Start(ctx, request)
	if startErr != nil {
		return reportFailure(startErr)
	}
	_, _ = fmt.Fprintf(info, "Run %s started\n", runID)

	status, watchErr := watchRun(ctx, client, runID, info)
	if watchErr != nil {
		return reportFailure(watchErr)
	}

	result, resultErr := client.Result(ctx)
	if resultErr != nil {
		return reportFailure(resultErr)
	}
	return reportRunOutcome(status, result, flags)
}

// runOutcomeError is a run that did not complete, with the daemon's
// classified cause and next step when it gave one.
func runOutcomeError(status api.Stats, result api.TestResultResponse) error {
	switch {
	case status.ErrorMessage != "":
		return apierr.New(apierr.Precondition,
			fmt.Sprintf("Run %s failed: %s", status.SuiteID, status.ErrorMessage), status.ErrorHint)
	case result.Error != "":
		return fmt.Errorf("run %s: %s", status.SuiteID, result.Error)
	default:
		return fmt.Errorf("run %s ended %s", status.SuiteID, status.TestStatus)
	}
}

// reportRunOutcome prints the daemon's result in the requested format and
// turns every run that is not an explicit pass into a non-zero exit: a failed,
// cancelled or broken run is exitError, and one that finished without a verdict is
// runInconclusive.
func reportRunOutcome(status api.Stats, result api.TestResultResponse, flags *testCmdFlags) error {
	switch {
	case flags.jsonOutput:
		data, err := json.MarshalIndent(result, "", "  ")
		if err != nil {
			return fmt.Errorf("encode result: %w", err)
		}
		_, _ = fmt.Fprintf(os.Stdout, "%s\n", string(data))
	case flags.csvOutput:
		renderCSV(withLinkSpeed(stepRows(result.Steps), result.LinkSpeed))
	default:
		_, _ = fmt.Fprintf(os.Stdout, "\n\nRun %s %s\n", status.SuiteID, status.TestStatus)
		if result.Verdict != "" {
			_, _ = fmt.Fprintf(os.Stdout, "Verdict: %s\n", result.Verdict)
		}
		if result.Message != "" {
			_, _ = fmt.Fprintf(os.Stdout, "%s\n", result.Message)
		}
		if link := result.LinkSpeed; link != nil {
			_, _ = fmt.Fprintf(
				os.Stdout,
				"Link speed: %g Mbps, %s.%s\n",
				link.Mbps,
				linkSpeedSource(*link),
				link.Why(),
			)
		}
		if result.StemVersion != "" {
			_, _ = fmt.Fprintf(os.Stdout, "Measured by stem %s (%s)\n", result.StemVersion, result.StemCommit)
		}
		renderSteps(result.Steps)
	}

	switch {
	case status.TestStatus != "completed":
		return reportFailure(runOutcomeError(status, result))
	case result.Verdict == modtypes.VerdictPass:
		return nil
	case result.Verdict == modtypes.VerdictInconclusive:
		_, _ = fmt.Fprintf(os.Stderr, "Run %s finished without a verdict.\n", status.SuiteID)
		for _, step := range result.Steps {
			if step.Result != nil && step.Result.Verdict == modtypes.VerdictInconclusive {
				_, _ = fmt.Fprintf(os.Stderr, "  %s: %s\n", step.TestType, stepReason(step))
			}
		}
		return withExitCode(runInconclusive, errRunInconclusive)
	default:
		return reportFailure(runOutcomeError(status, result))
	}
}

// errRunInconclusive is a run that finished and passed nothing.
var errRunInconclusive = errors.New("the run finished without a verdict")
