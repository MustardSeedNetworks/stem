// SPDX-License-Identifier: BUSL-1.1

package logging

import (
	"net/http"
	"strings"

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

// GetClientIP extracts client IP from request for logging and display purposes.
//
// SECURITY WARNING:
// This function returns UNTRUSTED IP addresses that can be spoofed by malicious clients.
// It checks X-Forwarded-For and X-Real-IP headers which are trivially spoofed.
//
// TRUST MODEL:
// - X-Forwarded-For: UNTRUSTED - Any client can set this header to any value
// - X-Real-IP: UNTRUSTED - Any client can set this header to any value
// - r.RemoteAddr: TRUSTED - This is the actual TCP connection source
//
// USE CASES:
// - OK for logging/debugging (helps in reverse proxy scenarios)
// - OK for display in admin dashboards
// - NEVER use for rate limiting
// - NEVER use for access control or security decisions
// - NEVER use for ban lists or IP blocking.
func GetClientIP(r *http.Request) string {
	// Check X-Forwarded-For header (UNTRUSTED - can be spoofed by clients).
	if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
		parts := strings.Split(xff, ",")
		if len(parts) > 0 {
			clientIP := strings.TrimSpace(parts[0])
			Get().DebugContext(r.Context(), "Request includes X-Forwarded-For header (UNTRUSTED)",
				"xff_value", xff,
				"parsed_ip", clientIP,
				"remote_addr", r.RemoteAddr,
				"security_note", "XFF can be spoofed - only use for logging, not security decisions")
			return clientIP
		}
	}

	// Check X-Real-IP header (UNTRUSTED - can be spoofed by clients).
	if xri := r.Header.Get("X-Real-IP"); xri != "" {
		Get().DebugContext(r.Context(), "Request includes X-Real-IP header (UNTRUSTED)",
			"xri_value", xri,
			"remote_addr", r.RemoteAddr,
			"security_note", "X-Real-IP can be spoofed - only use for logging, not security decisions")
		return xri
	}

	// Fall back to RemoteAddr (TRUSTED - the only reliable source)
	addr := r.RemoteAddr
	if idx := strings.LastIndex(addr, ":"); idx != -1 {
		addr = addr[:idx]
	}
	return addr
}
