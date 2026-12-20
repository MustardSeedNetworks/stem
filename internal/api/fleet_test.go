package api_test

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestVersionNamesTheProduct(t *testing.T) {
	s := setupTestServer(t)
	w := httptest.NewRecorder()
	s.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/__version", nil))

	var doc map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &doc); err != nil {
		t.Fatalf("decode /__version: %v", err)
	}
	if doc["product"] != "stem" {
		t.Errorf("product = %v, want stem", doc["product"])
	}
}

func TestSiblingsRequiresSession(t *testing.T) {
	s := setupTestServer(t)

	w := httptest.NewRecorder()
	s.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/v1/fleet/siblings", nil))
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated status = %d, want 401", w.Code)
	}

	// The handler answers for the address the request arrived on, which a live
	// listener puts in the context.
	local := &net.TCPAddr{IP: net.IPv4(192, 0, 2, 10), Port: 8444}
	req := httptest.NewRequest(http.MethodGet, "/api/v1/fleet/siblings", nil)
	req = req.WithContext(context.WithValue(req.Context(), http.LocalAddrContextKey, net.Addr(local)))
	req.Header.Set("Authorization", "Bearer "+loginToken(t, s))
	w = httptest.NewRecorder()
	s.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("authenticated status = %d, want 200", w.Code)
	}
	var body struct {
		Siblings *[]json.RawMessage `json:"siblings"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil || body.Siblings == nil {
		t.Fatalf("body %q has no siblings array (err %v)", w.Body.String(), err)
	}
}
