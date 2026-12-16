// SPDX-License-Identifier: BUSL-1.1

//go:build linux

package ifapproval

import (
	"context"

	"github.com/MustardSeedNetworks/foundation/pkg/ifpolicy"
)

// platformHelper records through the root helper's socket (ADR-0013): the
// Linux package runs the daemon as the stem account, which cannot write the
// root-owned file.
func platformHelper() sender {
	return func(ctx context.Context, request ifpolicy.Request[string]) (ifpolicy.Reply, error) {
		return ifpolicy.Send(ctx, SocketPath, ifpolicy.Names{}, request)
	}
}
