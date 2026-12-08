// SPDX-License-Identifier: BUSL-1.1

package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/MustardSeedNetworks/foundation/pkg/apierr"

	"github.com/MustardSeedNetworks/stem/internal/logging"
)

// decodeJSONStrict reads and validates JSON from r.Body into dst. It applies
// [http.MaxBytesReader] to cap memory, DisallowUnknownFields to reject typoed
// keys, and rejects trailing data after the JSON object.
//
// On any decode failure it writes a structured error response (400, naming
// the limit for an oversized body) and returns false; the caller
// should return immediately. On success it returns true and dst is
// populated.
//
// Pass maxSize as a per-call-site limit. Most handlers pass maxRequestBodySize
// from the package-level constant; auth/MFA endpoints may want a smaller cap.
func decodeJSONStrict(w http.ResponseWriter, r *http.Request, dst any, maxSize int64) bool {
	return decodeJSONStrictWith(w, r, dst, maxSize)
}

// decodeJSONStrictWith is the variant of decodeJSONStrict that carries extra
// structured log fields (e.g., client_ip on auth flows, username on MFA
// verifications) into the WARN line on decode failure.
//
// Same contract as decodeJSONStrict otherwise. Use this for auth, MFA, and
// recovery endpoints where preserving the audit-log breadcrumb matters — the
// security team relies on those fields to spot brute-force patterns.
func decodeJSONStrictWith(
	w http.ResponseWriter,
	r *http.Request,
	dst any,
	maxSize int64,
	extraAttrs ...any,
) bool {
	r.Body = http.MaxBytesReader(w, r.Body, maxSize)

	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()

	logger := logging.FromContext(r.Context())

	if err := decoder.Decode(dst); err != nil {
		if _, ok := errors.AsType[*http.MaxBytesError](err); ok {
			attrs := append([]any{"max_size", maxSize}, extraAttrs...)
			logger.WarnContext(r.Context(), "Request body too large", attrs...)
			writeError(w, r, apierr.New(apierr.InvalidInput,
				fmt.Sprintf("The request body is larger than the %d-byte limit.", maxSize),
				"Send a smaller request body."))
			return false
		}
		attrs := append([]any{"error", err}, extraAttrs...)
		logger.WarnContext(r.Context(), "Invalid request body", attrs...)
		// Don't leak json parser internals to clients.
		writeError(w, r, decodeFailure(err))
		return false
	}

	// Reject "smuggled" data after the top-level JSON object — multiple
	// concatenated payloads, trailing garbage, etc.
	if decoder.More() {
		logger.WarnContext(r.Context(), "Unexpected trailing data after JSON object", extraAttrs...)
		writeError(w, r, apierr.New(apierr.InvalidInput,
			"The request body has trailing data after its JSON object.",
			"Send exactly one JSON object."))
		return false
	}

	return true
}

// decodeFailure names what was wrong with a body that did not decode: a field
// the endpoint does not take (often a renamed one), or JSON that does not
// parse. The parser's own text names internals, so it goes only to the log.
func decodeFailure(err error) *apierr.Error {
	if field, ok := strings.CutPrefix(err.Error(), "json: unknown field "); ok {
		field = strings.Trim(field, `"`)
		return apierr.Wrap(err, apierr.InvalidInput,
			fmt.Sprintf("The request has a field this endpoint does not accept: %s.", field),
			"Remove it; the API reference (docs/openapi.yaml) lists the fields each endpoint takes.").WithField(field)
	}
	return apierr.Wrap(err, apierr.InvalidInput,
		"The request body is not valid JSON for this endpoint.",
		"Send one JSON object with only the fields this endpoint documents.")
}
