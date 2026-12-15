// SPDX-License-Identifier: BUSL-1.1

package main

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"

	"github.com/MustardSeedNetworks/foundation/pkg/ifpolicy"

	"github.com/MustardSeedNetworks/stem/internal/ifapproval"
)

func TestInterfaceCommand(t *testing.T) {
	host, err := ifpolicy.HostInterfaces()
	if err != nil || len(host) == 0 {
		t.Skip("no network interface available")
	}
	name := host[0]
	store := ifapproval.Own(filepath.Join(t.TempDir(), ifapproval.FileName))

	steps := []struct {
		args    []string
		wantOut string
		wantErr string
	}{
		{args: []string{"list"}, wantOut: "No interface is approved"},
		{args: []string{"approve", name}, wantOut: "Approved " + name},
		{args: []string{"approve", name}, wantOut: "already approved"},
		{args: []string{"list"}, wantOut: name + "\n"},
		{args: []string{"remove", name}, wantOut: "Withdrew " + name},
		{args: []string{"remove", name}, wantErr: "is not approved"},
		{args: []string{"approve", "stem-no-such-if0"}, wantErr: "does not exist on this host"},
		{args: []string{"approve"}, wantErr: "takes one interface name"},
		{args: []string{"list", "extra"}, wantErr: "takes no arguments"},
		{args: []string{"grant", name}, wantErr: "unknown action"},
		{args: nil, wantErr: "name an action"},
	}
	for _, step := range steps {
		var out bytes.Buffer
		runErr := runInterface(store, step.args, &out)
		if step.wantErr != "" {
			if runErr == nil || !strings.Contains(runErr.Error(), step.wantErr) {
				t.Fatalf("%v: err = %v, want %q", step.args, runErr, step.wantErr)
			}
			continue
		}
		if runErr != nil || !strings.Contains(out.String(), step.wantOut) {
			t.Fatalf("%v: out %q, err %v; want %q", step.args, out.String(), runErr, step.wantOut)
		}
	}
}

// Only the administrator account edits the installed file, and the refusal
// is the command to run instead.
func TestInterfaceCommandNamesSudoWhenNotTheOwner(t *testing.T) {
	store := ifapproval.Installed()
	if store.Writable() {
		t.Skip("running as root: the installed file is writable")
	}
	err := runInterface(store, []string{"approve", "eth1"}, &bytes.Buffer{})
	if err == nil || !strings.Contains(err.Error(), ifapproval.Command("eth1")) {
		t.Fatalf("err = %v, want the administrator command", err)
	}
}
