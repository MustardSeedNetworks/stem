// SPDX-License-Identifier: BUSL-1.1

package support

import (
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
	"slices"

	"github.com/MustardSeedNetworks/foundation/pkg/redact"
)

// sensitiveKey names a JSON field of a bundled configuration whose value is a
// credential or must not leave the host: stem's policy on top of the shared
// redactor's credential vocabulary.
var sensitiveKey = regexp.MustCompile(
	`(?i)pass(word|wd|phrase)?|hash|token|secret|key|license|credential|salt|jwt|auth|webhook|receiver|hook`,
)

// bundleRedactor is the shared redactor plus the names stem's bundle
// scrubber removed beyond the shared vocabulary: password hashes and salts,
// licence keys, alert receivers and webhooks, any "pass" or "key" name, and
// what stem's logger also named (auth, client_id).
func bundleRedactor() *redact.Redactor {
	return redact.New(redact.Options{Names: []string{
		"pass", "hash", "salt", "key", "license", "receiver", "hook", "auth", "client_id",
	}})
}

// ScrubText removes credentials from free text: the known values first, in
// every form text quotes them, because they are exact and a secret that looks
// like a word is removed by value rather than by pattern, then everything
// still shaped like one.
func ScrubText(text string, secrets []string) string {
	return bundleRedactor().String(redact.Values(text, secrets))
}

// RedactJSON returns data with its credentials replaced by the placeholder,
// the structure intact, together with the credential values it removed so log
// text elsewhere in the bundle can be scrubbed of them too.
//
// With everyString set every string leaf is removed, which is what the
// administrator credential file gets: its shape is known, and a field added
// to it later is hidden by default rather than leaked by default. Otherwise a
// leaf is removed when its key names a credential.
func RedactJSON(data []byte, everyString bool) ([]byte, []string, error) {
	var document any
	if err := json.Unmarshal(data, &document); err != nil {
		return nil, nil, fmt.Errorf("decode: %w", err)
	}
	var removed []string
	document = redactValue(document, "", everyString, &removed)
	out, err := json.MarshalIndent(document, "", "  ")
	if err != nil {
		return nil, nil, fmt.Errorf("encode: %w", err)
	}
	slices.Sort(removed)
	return append(out, '\n'), slices.Compact(removed), nil
}

func redactValue(value any, key string, everyString bool, removed *[]string) any {
	switch typed := value.(type) {
	case map[string]any:
		for name, child := range typed {
			typed[name] = redactValue(child, name, everyString, removed)
		}
		return typed
	case []any:
		for i, child := range typed {
			typed[i] = redactValue(child, key, everyString, removed)
		}
		return typed
	case string:
		if typed == "" {
			return typed
		}
		if everyString || sensitiveKey.MatchString(key) {
			*removed = append(*removed, typed)
			return redact.Placeholder
		}
		return stripURLCredentials(typed, removed)
	default:
		return value
	}
}

// stripURLCredentials removes the password from a URL-valued string, and the
// whole userinfo with it, and records what it removed so the same text in the
// log is scrubbed by value. A string that is not a URL passes through the
// pattern scrub.
func stripURLCredentials(value string, removed *[]string) string {
	parsed, err := url.Parse(value)
	if err != nil || parsed.Host == "" || parsed.User == nil {
		return ScrubText(value, nil)
	}
	if password, set := parsed.User.Password(); set {
		*removed = append(*removed, password)
	}
	if name := parsed.User.Username(); name != "" {
		*removed = append(*removed, name)
	}
	parsed.User = nil
	return ScrubText(parsed.String(), nil)
}
