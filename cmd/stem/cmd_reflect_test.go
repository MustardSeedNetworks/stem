// SPDX-License-Identifier: BUSL-1.1

package main

import (
	"encoding/json"
	"flag"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/MustardSeedNetworks/stem/internal/help"
	reflectorConfig "github.com/MustardSeedNetworks/stem/internal/reflector/config"
)

// CT307 reflects NetAlly traffic on UDP 3842 in mac-ip mode; that is the
// lab's acceptance condition, so it is pinned at the settings the CLI sends
// to the daemon rather than at a local dataplane config it no longer builds.
func TestNetAllyProfilePreservesUDPPorts(t *testing.T) {
	if mode := getReflectionMode("netally"); mode != "mac-ip" {
		t.Fatalf("NetAlly reflection mode = %q, want mac-ip", mode)
	}
	if port := getReflectorPort("netally", 0); port != 3842 {
		t.Fatalf("NetAlly reflector port = %d, want 3842", port)
	}
}

func TestParseReflectFlags(t *testing.T) {
	tests := []struct {
		name string
		args []string
		want reflectCmdArgs
	}{
		{
			name: "defaults",
			args: nil,
			want: reflectCmdArgs{profile: DefaultProfile},
		},
		{
			name: "long spellings",
			args: []string{
				"--interface",
				"eth0",
				"--profile",
				"custom",
				"--port",
				"3842",
				"--oui",
				"00:c0:17",
			},
			want: reflectCmdArgs{iface: "eth0", profile: "custom", port: 3842, oui: "00:c0:17"},
		},
		{
			name: "interface shorthand",
			args: []string{"-i", "eth1"},
			want: reflectCmdArgs{iface: "eth1", profile: DefaultProfile},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, _, err := parseReflectFlags(tt.args)
			if err != nil {
				t.Fatalf("parseReflectFlags(%v) error: %v", tt.args, err)
			}
			if *got != tt.want {
				t.Errorf("parseReflectFlags(%v) = %+v, want %+v", tt.args, *got, tt.want)
			}
		})
	}
}

// The CLI, the help and the API schema offer the profiles the daemon accepts,
// no more and no fewer: the help once offered one the daemon refused. The web
// page is held to the schema by ReflectorSection.test.tsx.
func TestEverySurfaceOffersTheSameProfiles(t *testing.T) {
	want := reflectorConfig.Profiles()
	for _, name := range want {
		if _, _, err := parseReflectFlags([]string{"-i", "eth0", "--profile", name}); err != nil {
			t.Errorf("--profile %s = %v, want it accepted", name, err)
		}
	}
	for _, name := range []string{"ito", "nonsense"} {
		_, _, err := parseReflectFlags([]string{"-i", "eth0", "--profile", name})
		if err == nil || !strings.Contains(err.Error(), reflectorConfig.ProfileChoices()) {
			t.Errorf("--profile %s = %v, want a refusal that lists the profiles", name, err)
		}
	}

	var usage strings.Builder
	printUsage(&usage)
	if !strings.Contains(usage.String(), "Preset profile: "+reflectorConfig.ProfileChoices()) {
		t.Error("stem --help does not list the profiles")
	}
	reflect := help.ReflectCommand()
	flagAt := slices.IndexFunc(reflect.Flags, func(f help.FlagHelp) bool { return f.Long == "--profile" })
	if flagAt < 0 || !strings.HasSuffix(reflect.Flags[flagAt].TechDesc, reflectorConfig.ProfileChoices()) {
		t.Error("stem help reflect does not list the profiles")
	}

	data, err := os.ReadFile(filepath.Join("..", "..", "docs", "schemas", "api", "reflector-config.schema.json"))
	if err != nil {
		t.Fatal(err)
	}
	var schema struct {
		Defs struct {
			ReflectorConfig struct {
				Properties struct {
					Profile struct {
						Enum []string `json:"enum"`
					} `json:"profile"`
				} `json:"properties"`
			} `json:"ReflectorConfig"`
		} `json:"$defs"`
	}
	if err = json.Unmarshal(data, &schema); err != nil {
		t.Fatal(err)
	}
	if got := schema.Defs.ReflectorConfig.Properties.Profile.Enum; !slices.Equal(got, want) {
		t.Errorf("the API schema lists %v, want %v; run make schema", got, want)
	}
}

// The daemon applies --port and --oui to the custom profile alone, so with any
// other they are refused rather than dropped (stem#2578).
func TestParseReflectFlagsRefusesFiltersANamedProfileIgnores(t *testing.T) {
	for _, args := range [][]string{
		{"--port", "4000"},
		{"--oui", "00:c0:17"},
		{"--profile", "netally", "--port", "3842"},
		{"--profile", "msn", "--oui", "00:c0:17"},
	} {
		_, _, err := parseReflectFlags(append([]string{"-i", "eth0"}, args...))
		if err == nil || !strings.Contains(err.Error(), "--profile custom") {
			t.Errorf("parseReflectFlags(%v) = %v, want a refusal naming --profile custom", args, err)
		}
	}
}

func TestUDPPort(t *testing.T) {
	if got := udpPort(0); got != "any UDP port" {
		t.Errorf("udpPort(0) = %q", got)
	}
	if got := udpPort(4000); got != "UDP 4000" {
		t.Errorf("udpPort(4000) = %q", got)
	}
}

// TestParseReflectFlagsRejectsAnOutOfRangePort: --port is parsed as a uint and
// narrowed to uint16, so a value above 65535 has to be refused rather than
// wrapped into a different port.
func TestParseReflectFlagsRejectsAnOutOfRangePort(t *testing.T) {
	_, _, err := parseReflectFlags([]string{"-i", "eth0", "--port", "70000"})
	if err == nil {
		t.Fatal("parseReflectFlags(--port 70000) = nil error")
	}
	if !strings.Contains(err.Error(), "70000") {
		t.Errorf("error %v does not name the rejected port", err)
	}
}

func TestRequireReflectInterface(t *testing.T) {
	fs := flag.NewFlagSet(subReflect, flag.ContinueOnError)
	fs.SetOutput(io.Discard)

	if err := requireReflectInterface("eth0", fs); err != nil {
		t.Errorf("requireReflectInterface(eth0) = %v, want nil", err)
	}

	var err error
	out := captureStderr(t, func() { err = requireReflectInterface("", fs) })
	if err == nil {
		t.Fatal("requireReflectInterface(\"\") = nil error")
	}
	if !strings.Contains(out, "--interface is required") {
		t.Errorf("output %q does not say the interface is required", out)
	}
}

// TestGetReflectorPortPrefersTheRequestedPort: --port overrides the profile's
// port, and 0 means "whatever the profile says".
func TestGetReflectorPortPrefersTheRequestedPort(t *testing.T) {
	if got := getReflectorPort("custom", 9999); got != 9999 {
		t.Errorf("getReflectorPort(custom, 9999) = %d, want 9999", got)
	}
	if got := getReflectorPort("netally", 0); got != 3842 {
		t.Errorf("getReflectorPort(netally, 0) = %d, want the profile's 3842", got)
	}
}

func TestPrintReflectorStartup(t *testing.T) {
	out := captureStdout(t, func() {
		printReflectorStartup(
			&reflectCmdArgs{iface: "eth0", profile: "custom", port: 3842, oui: "00:c0:17"},
		)
	})

	for _, want := range []string{"Interface:  eth0", "Profile:    custom", "Port:       3842", "OUI:        00:c0:17"} {
		if !strings.Contains(out, want) {
			t.Errorf("startup banner is missing %q:\n%s", want, out)
		}
	}
}

// TestPrintReflectorStartupOmitsUnsetOptionalFields: an unset port or OUI is
// left out rather than printed as a zero value.
func TestPrintReflectorStartupOmitsUnsetOptionalFields(t *testing.T) {
	out := captureStdout(t, func() {
		printReflectorStartup(&reflectCmdArgs{iface: "eth0", profile: DefaultProfile})
	})

	if strings.Contains(out, "Port:") {
		t.Errorf("startup banner printed a port that was never set:\n%s", out)
	}
	if strings.Contains(out, "OUI:") {
		t.Errorf("startup banner printed an OUI that was never set:\n%s", out)
	}
}
