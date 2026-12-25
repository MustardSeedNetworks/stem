// SPDX-License-Identifier: BUSL-1.1

package api

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/MustardSeedNetworks/roots/pkg/csrf"
)

// bodyAfter is a request body that runs before when it is first read.
type bodyAfter struct {
	io.Reader

	before func()
}

func (b *bodyAfter) Read(p []byte) (int, error) {
	if b.before != nil {
		b.before()
		b.before = nil
	}
	return b.Reader.Read(p)
}

// heldRequest is a request in a new browser session that runs before once its
// body is asked for.
func heldRequest(t *testing.T, s *Server, method, path, body string, before func()) *http.Request {
	t.Helper()
	tokens, err := s.sessions.Start(stepUpAdmin)
	if err != nil {
		t.Fatalf("start a browser session: %v", err)
	}
	req := httptest.NewRequest(method, path, &bodyAfter{Reader: strings.NewReader(body), before: before})
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+tokens.Access)
	key, _ := s.csrfSessionKey(req)
	token, err := s.csrfManager.GetOrCreate(key)
	if err != nil {
		t.Fatalf("CSRF token: %v", err)
	}
	req.Header.Set(csrf.HeaderName, token)
	claims, err := s.extractClaims(req)
	if err != nil {
		t.Fatalf("read the session: %v", err)
	}
	confirmed, _, err := s.authManager.StepUps().GrantVerified(t.Context(), claims,
		func(context.Context) error { return nil })
	if err != nil {
		t.Fatalf("grant step-up: %v", err)
	}
	req.Header.Set(StepUpHeader, confirmed)
	return req
}

type heldWrite struct{ method, path string }

// heldWrites are the writes behind a sign-in, from the route list, so a new one
// is covered the day it is added.
func heldWrites(t *testing.T) []heldWrite {
	t.Helper()
	var writes []heldWrite
	for _, p := range RouteManifest() {
		if !p.Auth || p.Hidden {
			continue
		}
		if p.SelfRecheck {
			t.Errorf("%s checks its caller itself and has no test here", p.Path)
		}
		path := strings.NewReplacer("{", "", "}", "").Replace(p.Path)
		for _, method := range p.Methods {
			if method != http.MethodGet && method != http.MethodHead {
				writes = append(writes, heldWrite{method, path})
			}
		}
	}
	if len(writes) == 0 {
		t.Fatal("no write to check")
	}
	return writes
}

func TestEveryWriteChecksTheSession(t *testing.T) {
	for _, recovery := range []bool{true, false} {
		t.Run(fmt.Sprintf("recovery=%v", recovery), func(t *testing.T) {
			s, _ := stepUpServer(t)
			hash := s.authManager.GetPasswordHash()
			for i, write := range heldWrites(t) {
				read := false
				req := heldRequest(t, s, write.method, write.path, "{}", func() {
					read = true
					next := fmt.Sprintf("%s%d", hash, i%10)
					if err := s.authManager.ReplaceCredential(next, recovery); err != nil {
						t.Fatalf("end the session: %v", err)
					}
				})
				req.RemoteAddr = fmt.Sprintf("192.0.2.%d:1", i%250+1)
				w := httptest.NewRecorder()
				s.ServeHTTP(w, req)
				if w.Code != http.StatusUnauthorized || !read {
					t.Errorf("%s %s: %d, body read %v; want 401 after the body: %s",
						write.method, write.path, w.Code, read, w.Body)
				}
			}
		})
	}
}
