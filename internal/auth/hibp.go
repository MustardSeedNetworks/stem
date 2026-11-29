// SPDX-License-Identifier: BUSL-1.1

package auth

import (
	"bufio"
	"context"
	"crypto/sha1" //nolint:gosec // SHA-1 is the only hash HIBP exposes (k-anonymity API).
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"
)

// HIBP integration constants. See https://haveibeenpwned.com/API/v3#PwnedPasswords.
const (
	// hibpDefaultEndpoint is the public k-anonymity range endpoint.
	hibpDefaultEndpoint = "https://api.pwnedpasswords.com/range/"
	// hibpUserAgent identifies this client to HIBP per their TOS.
	hibpUserAgent = "stem/security-check"
	// hibpTimeout is the maximum time we'll wait for an HIBP response.
	// Set deliberately short — a slow network must not stall a password
	// change for 30 seconds while DNS times out.
	hibpTimeout = 5 * time.Second
	// hibpPrefixLen is the SHA-1 hex prefix length expected by the
	// k-anonymity API.
	hibpPrefixLen = 5
	// hibpEnableEnv is the operator opt-in. The check is offline unless it
	// is exactly "1", because the product makes no outbound call that an
	// operator has not enabled.
	hibpEnableEnv = "STEM_ENABLE_HIBP"
	// hibpSuccessStatusClass is the integer-divided value of HTTP 2xx
	// status codes (status / 100 == 2).
	hibpSuccessStatusClass = 2
)

// ErrHIBPUnavailable wraps every reason a lookup could not answer: no
// network, a timeout, a non-2xx status or an unreadable body. The password
// policy treats any lookup error as "not checked", never as a rejection, so
// an unreachable third party cannot lock an operator out of setting a
// password.
var ErrHIBPUnavailable = errors.New("hibp api unavailable")

// HIBPEnabled reports whether the operator has opted in to HIBP breach
// checks via [hibpEnableEnv]. Any other value, including unset, keeps the
// check offline.
func HIBPEnabled() bool {
	return os.Getenv(hibpEnableEnv) == "1"
}

// HIBPChecker looks a password up in the HIBP Pwned Passwords corpus through
// the k-anonymity range API. It is a passwordpolicy.BreachChecker; stem only
// passes one to the policy when [HIBPEnabled].
//
// The password leaves Count only as a SHA-1 hex prefix (5 chars) per the
// k-anonymity protocol — the full hash is never sent.
type HIBPChecker struct {
	// Endpoint is the range URL prefix the hash prefix is appended to.
	Endpoint string
	// Client sends the request.
	Client *http.Client
}

// NewHIBPChecker returns a checker for the public HIBP endpoint.
func NewHIBPChecker() HIBPChecker {
	return HIBPChecker{Endpoint: hibpDefaultEndpoint, Client: &http.Client{Timeout: hibpTimeout}}
}

// Count returns how many times the corpus has seen password, or an error
// wrapping [ErrHIBPUnavailable] when the API did not answer.
func (c HIBPChecker) Count(ctx context.Context, password string) (int, error) {
	// CodeQL go/weak-sensitive-data-hashing (alert #100): false positive.
	// This SHA-1 digest is never stored, compared for auth, or used as a
	// password hash — it exists only to build the k-anonymity range query
	// (first 5 hex chars) that the HIBP Pwned Passwords API mandates. The
	// full hash never leaves this function, and the API's protocol is
	// fixed to SHA-1; a "stronger" hash would simply not match HIBP's
	// corpus. See https://haveibeenpwned.com/API/v3#PwnedPasswords.
	// nosemgrep: go.lang.security.audit.crypto.use_of_weak_crypto.use-of-sha1 -- HIBP k-anonymity API mandates SHA-1, same rationale as the #nolint
	hash := sha1.Sum([]byte(password)) //nolint:gosec // HIBP requires SHA-1.
	hex := strings.ToUpper(hex.EncodeToString(hash[:]))
	prefix := hex[:hibpPrefixLen]
	suffix := hex[hibpPrefixLen:]

	ctx, cancel := context.WithTimeout(ctx, hibpTimeout)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.Endpoint+prefix, nil)
	if err != nil {
		return 0, fmt.Errorf("build hibp request: %w", err)
	}
	req.Header.Set("User-Agent", hibpUserAgent)

	resp, err := c.Client.Do(req)
	if err != nil {
		return 0, fmt.Errorf("%w: %w", ErrHIBPUnavailable, err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode/100 != hibpSuccessStatusClass {
		return 0, fmt.Errorf("%w: status %d", ErrHIBPUnavailable, resp.StatusCode)
	}

	count, err := parseHIBPRangeBody(resp.Body, suffix)
	if err != nil {
		return 0, fmt.Errorf("%w: %w", ErrHIBPUnavailable, err)
	}
	return count, nil
}

// parseHIBPRangeBody scans the `<suffix>:<count>` lines returned by
// the range endpoint and returns the count matching `wantSuffix`
// (case-insensitive). Returns 0 if not found.
func parseHIBPRangeBody(body io.Reader, wantSuffix string) (int, error) {
	scanner := bufio.NewScanner(body)
	wantUpper := strings.ToUpper(wantSuffix)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		gotSuffixRaw, countRaw, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		if strings.ToUpper(gotSuffixRaw) != wantUpper {
			continue
		}
		count, parseErr := strconv.Atoi(strings.TrimSpace(countRaw))
		if parseErr != nil {
			return 0, fmt.Errorf("bad count for suffix: %w", parseErr)
		}
		return count, nil
	}
	if err := scanner.Err(); err != nil {
		return 0, fmt.Errorf("scan hibp body: %w", err)
	}
	return 0, nil
}
