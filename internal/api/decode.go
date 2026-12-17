// SPDX-License-Identifier: BUSL-1.1

package api

import (
	"net/http"

	"github.com/MustardSeedNetworks/foundation/pkg/apierr"

	"github.com/MustardSeedNetworks/stem/internal/logging"
)

// decodeJSONStrict decodes r.Body into dst through [apierr.DecodeJSON]: capped
// at maxSize, unknown fields and trailing data refused. On failure it writes
// the 400 and returns false; the caller returns immediately.
//
// Most handlers pass maxRequestBodySize; auth and MFA endpoints may pass a
// smaller cap.
func decodeJSONStrict(w http.ResponseWriter, r *http.Request, dst any, maxSize int64) bool {
	return decodeJSONStrictWith(w, r, dst, maxSize)
}

// decodeJSONStrictWith is decodeJSONStrict with extra structured fields on the
// WARN line a failure logs (client_ip on auth flows, username on MFA), which
// the audit trail relies on to spot brute-force patterns.
func decodeJSONStrictWith(
	w http.ResponseWriter,
	r *http.Request,
	dst any,
	maxSize int64,
	extraAttrs ...any,
) bool {
	err := apierr.DecodeJSON(w, r, dst, maxSize)
	if err == nil {
		return true
	}
	attrs := append([]any{"error", err, "max_size", maxSize}, extraAttrs...)
	logging.FromContext(r.Context()).WarnContext(r.Context(), "Invalid request body", attrs...)
	writeError(w, r, err)
	return false
}
