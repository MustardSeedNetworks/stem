// SPDX-License-Identifier: BUSL-1.1

package support

import (
	"regexp"

	"github.com/MustardSeedNetworks/roots/pkg/redact"

	"github.com/MustardSeedNetworks/stem/internal/apitoken"
)

// apiTokenShape finds an API token wherever text holds one. Stem keeps only a
// token's hash, so it cannot look for the ones it issued by value.
var apiTokenShape = regexp.MustCompile(regexp.QuoteMeta(apitoken.Prefix) + `[0-9A-Za-z]+`)

// bundleRedactor is the shared redactor plus the names stem's bundle
// scrubber removed beyond the shared vocabulary: password hashes and salts,
// licence keys, alert receivers and webhooks, any "pass", "key" or "private"
// name, and what stem's logger also named (auth, client_id).
func bundleRedactor() *redact.Redactor {
	return redact.New(redact.Options{Names: []string{
		"pass", "hash", "salt", "key", "license", "receiver", "hook", "auth", "client_id", "private",
	}})
}

// ScrubText removes credentials from free text: the known values first, in
// every form text quotes them, because they are exact and a secret that looks
// like a word is removed by value rather than by pattern, then everything
// still shaped like one.
func ScrubText(text string, secrets []string) string {
	text = apiTokenShape.ReplaceAllString(redact.Values(text, secrets), redact.Placeholder)
	return bundleRedactor().String(text)
}

// RedactJSON returns data with its credentials replaced by the placeholder,
// the structure intact, together with the credential values it removed so log
// text elsewhere in the bundle can be scrubbed of them too. It is roots'
// [redact.Redactor.JSON] with stem's names.
//
// With everyString set every string leaf is removed, which is what the
// administrator credential file gets: its shape is known, and a field added
// to it later is hidden by default rather than leaked by default. Otherwise a
// leaf is removed when a key above it names a credential.
func RedactJSON(data []byte, everyString bool) ([]byte, []string, error) {
	var secret func(string) bool
	if everyString {
		secret = func(string) bool { return true }
	}
	return bundleRedactor().JSON(data, secret)
}
