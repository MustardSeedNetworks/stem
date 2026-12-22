// SPDX-License-Identifier: BUSL-1.1

package pairing

import (
	"encoding/base64"
	"slices"
)

// SealForTest gives body the prefix and checksum of a code, so that a fuzzer
// reaches what lies behind them.
func SealForTest(body []byte) string {
	return codePrefix + base64.RawURLEncoding.EncodeToString(append(slices.Clip(body), checksum(body)...))
}
