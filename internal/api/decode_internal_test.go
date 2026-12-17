// SPDX-License-Identifier: BUSL-1.1

package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type decodeFixture struct {
	Name string `json:"name"`
	Port int    `json:"port"`
}

func newDecodeRequest(body string) *http.Request {
	return httptest.NewRequest(http.MethodPost, "/", strings.NewReader(body))
}

func TestDecodeJSONStrict_ValidJSON(t *testing.T) {
	w := httptest.NewRecorder()
	r := newDecodeRequest(`{"name":"alpha","port":8080}`)
	var dst decodeFixture

	if !decodeJSONStrict(w, r, &dst, maxRequestBodySize) {
		t.Fatalf("expected success, got %d: %s", w.Code, w.Body.String())
	}
	if dst.Name != "alpha" || dst.Port != 8080 {
		t.Errorf("unexpected decode: %+v", dst)
	}
}

func TestDecodeJSONStrict_RejectsUnknownField(t *testing.T) {
	w := httptest.NewRecorder()
	r := newDecodeRequest(`{"name":"alpha","port":8080,"extra":"oops"}`)
	var dst decodeFixture

	if decodeJSONStrict(w, r, &dst, maxRequestBodySize) {
		t.Fatal("expected failure for unknown field")
	}
	if w.Code != http.StatusBadRequest {
		t.Errorf("expected 400, got %d", w.Code)
	}
}

func TestDecodeJSONStrict_ResponseIsValidJSON(t *testing.T) {
	// The error envelope itself must be valid JSON.
	w := httptest.NewRecorder()
	r := newDecodeRequest(`not json`)
	var dst decodeFixture

	_ = decodeJSONStrict(w, r, &dst, maxRequestBodySize)
	var envelope map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &envelope); err != nil {
		t.Fatalf("error response is not valid JSON: %v\n  body: %s", err, w.Body.String())
	}
}

func TestDecodeJSONStrictWith_ExtraAttrsCarried(t *testing.T) {
	// The variant signature accepts extra log attrs; success path should
	// still work and dst is populated. Asserting the WARN line itself is
	// covered by other slog-based tests in this package — here we just
	// guarantee the variant call shape compiles and behaves identically
	// to the base helper on the success path.
	w := httptest.NewRecorder()
	r := newDecodeRequest(`{"name":"alpha","port":8080}`)
	var dst decodeFixture

	if !decodeJSONStrictWith(w, r, &dst, maxRequestBodySize, "client_ip", "127.0.0.1") {
		t.Fatalf("expected success, got %d: %s", w.Code, w.Body.String())
	}
	if dst.Name != "alpha" {
		t.Errorf("unexpected decode: %+v", dst)
	}
}
