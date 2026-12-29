package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestClientIP_UsesLastXFFEntry(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("X-Forwarded-For", "1.2.3.4, 198.51.100.7")
	req.RemoteAddr = "10.0.0.1:12345"

	if got := clientIP(req); got != "198.51.100.7" {
		t.Fatalf("clientIP() = %q, want %q", got, "198.51.100.7")
	}
}

func TestCodeMatches_HomoglyphAndCaseFolding(t *testing.T) {
	// Cyrillic 'з' (U+0437) and 'а' (U+0430) folded to ASCII '3' and 'a'
	if !codeMatches("  АBС-З9  ", "abc-39") {
		t.Fatal("expected homoglyph/case-folded code to match")
	}
	if codeMatches("wrong-code", "abc-39") {
		t.Fatal("expected mismatched code to fail")
	}
}

func TestFailedLoginGuard_PerIPThrottling(t *testing.T) {
	g := newFailedLoginGuard()
	now := time.Now()

	for i := 0; i < loginMaxPerIP; i++ {
		if ok, _ := g.allow("203.0.113.10", now); !ok {
			t.Fatalf("attempt %d should be allowed", i+1)
		}
		g.fail("203.0.113.10", now)
	}

	if ok, _ := g.allow("203.0.113.10", now); ok {
		t.Fatal("6th attempt from same IP should be throttled")
	}
	if ok, _ := g.allow("203.0.113.99", now); !ok {
		t.Fatal("different IP must not be locked out")
	}

	g.reset("203.0.113.10")
	if ok, _ := g.allow("203.0.113.10", now); !ok {
		t.Fatal("reset IP should be allowed again")
	}
}

func TestDeviceLockAndSecurityMiddleware(t *testing.T) {
	t.Setenv("ACCESS_TOKEN", "testsecret234567")
	t.Setenv("DEVICE_UA", "")

	okHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	})
	handler := securityMiddleware(deviceLock(okHandler))

	// 1. Unauthenticated request is rejected with 403 and defensive headers
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("unauthenticated GET / status = %d, want 403", rec.Code)
	}
	if rec.Header().Get("X-Frame-Options") != "DENY" {
		t.Fatalf("missing X-Frame-Options: DENY")
	}

	// 2. Cross-site POST is blocked by CSRF guard even with valid cookie
	postReq := httptest.NewRequest(http.MethodPost, "/videos", strings.NewReader("url=jNQXAC9IVRw"))
	postReq.Host = "admin.example.com"
	postReq.Header.Set("Origin", "https://evil.example.com")
	postReq.AddCookie(&http.Cookie{Name: accessCookieName, Value: "testsecret234567"})
	postRec := httptest.NewRecorder()
	handler.ServeHTTP(postRec, postReq)
	if postRec.Code != http.StatusForbidden {
		t.Fatalf("cross-origin POST status = %d, want 403", postRec.Code)
	}

	// 3. Same-origin authenticated POST passes
	validPost := httptest.NewRequest(http.MethodPost, "/videos", strings.NewReader("url=jNQXAC9IVRw"))
	validPost.Host = "admin.example.com"
	validPost.Header.Set("Origin", "https://admin.example.com")
	validPost.AddCookie(&http.Cookie{Name: accessCookieName, Value: "testsecret234567"})
	validRec := httptest.NewRecorder()
	handler.ServeHTTP(validRec, validPost)
	if validRec.Code != http.StatusOK {
		t.Fatalf("same-origin authenticated POST status = %d, want 200", validRec.Code)
	}
}
