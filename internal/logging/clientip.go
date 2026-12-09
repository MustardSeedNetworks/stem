// SPDX-License-Identifier: BUSL-1.1

package logging

import (
	"net/http"

	fndratelimit "github.com/MustardSeedNetworks/foundation/pkg/ratelimit"
)

// TrustedProxiesEnv names the environment variable carrying the trusted-proxy
// list, comma separated addresses and CIDRs (for example
// "10.0.0.0/24,192.168.7.5"). Unset — the default — means loopback is the only
// trusted hop.
const TrustedProxiesEnv = "STEM_TRUSTED_PROXIES"

// loopbackProxies is stem's policy that a same-host reverse proxy is always
// trusted. Foundation trusts nothing implicitly, so stem lists it itself.
const loopbackProxies = "127.0.0.0/8,::1"

// ParseTrustedProxies parses the operator's trusted-proxy list and adds
// loopback, which stem always trusts. A malformed entry, or a prefix covering
// every address, is an error. An empty list leaves loopback as the only
// trusted hop.
func ParseTrustedProxies(list string) (fndratelimit.TrustedProxies, error) {
	return fndratelimit.ParseTrustedProxies(loopbackProxies + "," + list)
}

// SecurityClientIP returns the client address that may be used for security
// decisions: rate-limit buckets, failed-login counters, ban lists.
//
// It is the counterpart to [GetClientIP], and the difference is the whole
// point. GetClientIP returns whatever the client claimed, which is right for
// a log field and wrong for anything that decides. This returns the immediate
// TCP peer, and honours forwarding headers only when that peer is in trusted.
// The list is passed in rather than held in a package variable so each
// consumer that keys on this owns its copy; the zero value trusts no one.
func SecurityClientIP(r *http.Request, trusted fndratelimit.TrustedProxies) string {
	return trusted.ClientIP(r)
}
