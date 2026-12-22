// SPDX-License-Identifier: BUSL-1.1

package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"math"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/MustardSeedNetworks/stem/internal/api"
	"github.com/MustardSeedNetworks/stem/internal/daemonclient"
	reflectorConfig "github.com/MustardSeedNetworks/stem/internal/reflector/config"
	"github.com/MustardSeedNetworks/stem/internal/version"
)

func getReflectionMode(profile string) string {
	return reflectorConfig.SettingsForProfile(profile).Mode
}

func getReflectorPort(profile string, requested uint16) uint16 {
	if requested == 0 {
		return reflectorConfig.SettingsForProfile(profile).Port
	}
	return requested
}

// watchReflector prints the daemon's reflector counters until interrupted,
// then stops the daemon-owned reflector and prints its final totals.
func watchReflector(ctx context.Context, client *daemonclient.Client) error {
	// Polling outlives the interrupt: the reflector is the daemon's, and the
	// CLI has to read the final counters after asking it to stop.
	poll := context.WithoutCancel(ctx)

	var statsTick <-chan time.Time
	if stdout, err := os.Stdout.Stat(); err == nil && stdout.Mode()&os.ModeCharDevice != 0 {
		ticker := time.NewTicker(statsIntervalSeconds * time.Second)
		defer ticker.Stop()
		statsTick = ticker.C
	}

	for {
		select {
		case <-ctx.Done():
			_, _ = fmt.Fprintln(os.Stdout, "\nStopping reflector...")
			if err := client.Stop(poll); err != nil {
				return fmt.Errorf("ask the daemon to stop the reflector: %w", err)
			}
			stats, err := client.ReflectorStats(poll)
			if err != nil {
				return fmt.Errorf("read final reflector statistics: %w", err)
			}
			printReflectorTotals(stats)
			return nil
		case <-statsTick:
			stats, err := client.ReflectorStats(poll)
			if err != nil {
				return fmt.Errorf("read reflector statistics: %w", err)
			}
			printReflectorProgress(stats)
		}
	}
}

func printReflectorProgress(stats api.ReflectorStats) {
	_, _ = fmt.Fprintf(
		os.Stdout,
		"\r[Stats] RX: %d pkts | TX: %d pkts | RX bytes: %d | TX bytes: %d",
		stats.PacketsReceived, stats.PacketsReflected,
		stats.BytesReceived, stats.BytesReflected,
	)
	if stats.InterfaceReopens > 0 {
		_, _ = fmt.Fprintf(os.Stdout, " | interface re-created, reopened %d times", stats.InterfaceReopens)
	}
}

func printReflectorTotals(stats api.ReflectorStats) {
	_, _ = fmt.Fprintf(os.Stdout, "\nFinal Statistics:\n")
	_, _ = fmt.Fprintf(os.Stdout, "  Packets Received:  %d\n", stats.PacketsReceived)
	_, _ = fmt.Fprintf(os.Stdout, "  Packets Reflected: %d\n", stats.PacketsReflected)
	_, _ = fmt.Fprintf(os.Stdout, "  Bytes Received:    %d\n", stats.BytesReceived)
	_, _ = fmt.Fprintf(os.Stdout, "  Bytes Reflected:   %d\n", stats.BytesReflected)
	if stats.InterfaceReopens > 0 {
		_, _ = fmt.Fprintf(os.Stdout, "  Interface re-created; reflector reopened %d times\n", stats.InterfaceReopens)
	}
}

func reflectCmd(args []string) error {
	parsed, fs, parseErr := parseReflectFlags(args)
	if parseErr != nil {
		return reportFailure(parseErr)
	}

	if err := requireReflectInterface(parsed.iface, fs); err != nil {
		return err
	}

	// The reflector runs in the daemon, so it is one run the web UI can see
	// and stop, and one owner of the interface (#1166).
	client, err := daemonclient.Discover()
	if err != nil {
		return reportNoDaemon(err)
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	return runReflector(ctx, client, parsed)
}

// runReflector settles the start at boot, then starts and follows the
// daemon-owned reflector. It is separate from reflectCmd so the sequence can
// be driven in a test without flag parsing or a signal: the daemon refuses a
// configuration change while the reflector runs, so that comes first.
func runReflector(ctx context.Context, client *daemonclient.Client, parsed *reflectCmdArgs) error {
	printReflectorStartup(parsed)

	port := getReflectorPort(parsed.profile, parsed.port)
	recorded, err := settleStartAtBoot(ctx, client, parsed, port)
	if err != nil {
		return reportFailure(err)
	}
	printStartAtBoot(recorded)

	runID, startErr := client.StartReflector(ctx, parsed.iface, parsed.profile,
		api.ReflectorFilters{OUIFilter: parsed.oui, PortFilter: int(port)})
	if startErr != nil {
		return reportFailure(startErr)
	}

	_, _ = fmt.Fprintf(os.Stdout, "Run %s started on %s. Press Ctrl+C to stop.\n", runID, udpPort(port))
	return watchReflector(ctx, client)
}

func udpPort(port uint16) string {
	if port == 0 {
		return "any UDP port"
	}
	return fmt.Sprintf("UDP %d", port)
}

// settleStartAtBoot records or clears the start at boot when --at-boot says
// so, and otherwise leaves it as it is: it may have been set on the Reflector
// page (stem#2566). It returns the configuration that then applies.
func settleStartAtBoot(
	ctx context.Context, client *daemonclient.Client, parsed *reflectCmdArgs, port uint16,
) (api.ReflectorConfig, error) {
	if parsed.atBoot == nil {
		return client.ReflectorConfig(ctx)
	}
	if !*parsed.atBoot {
		return client.DisableReflectorAutostart(ctx)
	}
	cfg := api.ReflectorConfig{
		Profile:    parsed.profile,
		OUIFilter:  parsed.oui,
		PortFilter: int(port),
		Interface:  parsed.iface,
		Autostart:  true,
	}
	warning, err := client.ConfigureReflector(ctx, cfg)
	if err != nil {
		return api.ReflectorConfig{}, err
	}
	if warning != "" {
		_, _ = fmt.Fprintf(os.Stderr, "Warning: %s\n", warning)
	}
	return cfg, nil
}

func printStartAtBoot(recorded api.ReflectorConfig) {
	if !recorded.Autostart {
		_, _ = fmt.Fprintln(os.Stdout, "At boot:    off")
		return
	}
	_, _ = fmt.Fprintf(os.Stdout, "At boot:    on, %s with profile %s\n", recorded.Interface, recorded.Profile)
}

type reflectCmdArgs struct {
	iface   string
	profile string
	oui     string
	port    uint16
	atBoot  *bool // nil when the flag was not given
}

func parseReflectFlags(args []string) (*reflectCmdArgs, *flag.FlagSet, error) {
	fs := flag.NewFlagSet(subReflect, flag.ExitOnError)
	iface := fs.String("interface", "", "Network interface")
	fs.StringVar(iface, "i", "", "Network interface (shorthand)")
	profile := fs.String("profile", DefaultProfile, "Preset profile: "+reflectorConfig.ProfileChoices())
	port := fs.Uint("port", 0, "UDP port to answer on, with --profile custom (default: any)")
	oui := fs.String("oui", "", "Answer only this vendor prefix, with --profile custom")
	atBoot := fs.Bool("at-boot", false,
		"Start this reflector when the daemon starts; =false turns that off, no flag leaves it as it is")

	if err := fs.Parse(args); err != nil {
		return nil, fs, err
	}

	if *port > math.MaxUint16 {
		return nil, fs, fmt.Errorf("port %d out of valid range (0-%d)", *port, math.MaxUint16)
	}

	if err := reflectorConfig.ValidateProfile(*profile); err != nil {
		return nil, fs, fmt.Errorf("%w\nNext step: choose %s", err, reflectorConfig.ProfileChoices())
	}
	if *profile != reflectorConfig.ProfileCustom && (*port > 0 || *oui != "") {
		return nil, fs, fmt.Errorf(
			"--port and --oui need --profile custom: the %s profile has its own port setting and answers every sender\n"+
				"Next step: add --profile custom, or leave them out",
			*profile,
		)
	}

	parsed := &reflectCmdArgs{
		iface:   *iface,
		profile: *profile,
		port:    uint16(*port),
		oui:     *oui,
	}
	fs.Visit(func(f *flag.Flag) {
		if f.Name == "at-boot" {
			parsed.atBoot = atBoot
		}
	})
	return parsed, fs, nil
}

func requireReflectInterface(iface string, fs *flag.FlagSet) error {
	if iface == "" {
		err := errors.New(
			"--interface is required\nNext step: name the interface to reflect on, for example `stem reflect -i eth0`",
		)
		_, _ = fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		fs.Usage()
		return err
	}
	return nil
}

// printReflectorStartup echoes the settings the reflector is starting with.
// It reports no license state and never starts a trial: reflecting is the Free
// grant, and spending the 14 Professional days to run a free capability was
// wrong even on a healthy install — on a damaged one it overwrote the
// operator's license file (#1068).
func printReflectorStartup(parsed *reflectCmdArgs) {
	_, _ = fmt.Fprintf(os.Stdout, "%s %s - Reflector\n", ProductName, version.GetVersion())
	_, _ = fmt.Fprintf(os.Stdout, "Interface:  %s\n", parsed.iface)
	_, _ = fmt.Fprintf(os.Stdout, "Profile:    %s\n", parsed.profile)
	if parsed.port > 0 {
		_, _ = fmt.Fprintf(os.Stdout, "Port:       %d\n", parsed.port)
	}
	if parsed.oui != "" {
		_, _ = fmt.Fprintf(os.Stdout, "OUI:        %s\n", parsed.oui)
	}
}
