// SPDX-License-Identifier: BUSL-1.1

package api

import (
	"context"
	"testing"
)

func TestOneReportIsMadeAtATime(t *testing.T) {
	t.Parallel()
	var maker reportMaker
	end, ok := maker.begin(t.Context())
	if !ok {
		t.Fatal("the first report did not get its turn")
	}
	gone, leave := context.WithCancel(t.Context())
	leave()
	if _, ok = maker.begin(gone); ok {
		t.Error("a second report began while the first was being made")
	}
	end()
	if end, ok = maker.begin(t.Context()); !ok {
		t.Fatal("the turn was not given back")
	}
	end()
}
