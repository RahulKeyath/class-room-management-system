package httpx

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestRateLimiter(t *testing.T) {
	now := time.Date(2026, 11, 26, 9, 0, 0, 0, time.UTC)
	l := NewRateLimiter(3, time.Minute)
	l.now = func() time.Time { return now }

	for i := 0; i < 3; i++ {
		if ok, _ := l.Allow("a"); !ok {
			t.Fatalf("request %d refused", i+1)
		}
	}
	ok, wait := l.Allow("a")
	if ok || wait <= 0 || wait > 20*time.Second {
		t.Fatalf("fourth request: ok = %v, wait = %v", ok, wait)
	}
	// Other keys have their own budget
	if ok, _ := l.Allow("b"); !ok {
		t.Fatal("another key was refused")
	}
	// A third of the window earns one request back
	now = now.Add(20 * time.Second)
	if ok, _ := l.Allow("a"); !ok {
		t.Fatal("request refused after refill")
	}
	if ok, _ := l.Allow("a"); ok {
		t.Fatal("refill earned more than one request")
	}
}

func TestRateLimiterBoundsMemory(t *testing.T) {
	now := time.Now()
	l := NewRateLimiter(1, time.Second)
	l.now = func() time.Time { return now }
	l.maxKeys = 10
	for i := 0; i < 25; i++ {
		l.Allow(strings.Repeat("k", i+1))
	}
	if len(l.buckets) > l.maxKeys {
		t.Fatalf("tracking %d keys, cap %d", len(l.buckets), l.maxKeys)
	}
}

func TestRateLimiterMiddleware(t *testing.T) {
	l := NewRateLimiter(1, time.Hour)
	h := l.Middleware(func(r *http.Request) string { return r.RemoteAddr })(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	for i, want := range []int{http.StatusNoContent, http.StatusTooManyRequests} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/", nil))
		if rec.Code != want {
			t.Fatalf("request %d: status %d, want %d", i+1, rec.Code, want)
		}
		if want == http.StatusTooManyRequests && rec.Header().Get("Retry-After") == "" {
			t.Error("429 without Retry-After")
		}
	}
}

func TestCORS(t *testing.T) {
	next := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })
	tests := []struct {
		name, origin    string
		allowed         []string
		localhost       bool
		wantAllowOrigin string
	}{
		{"listed", "https://portal.example.edu", []string{"https://portal.example.edu"}, false, "https://portal.example.edu"},
		{"unlisted", "https://evil.example", []string{"https://portal.example.edu"}, false, ""},
		{"localhost in development", "http://localhost:8081", nil, true, "http://localhost:8081"},
		{"localhost in production", "http://localhost:8081", nil, false, ""},
		{"lookalike host", "http://localhost.evil.example", nil, true, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/", nil)
			req.Header.Set("Origin", tt.origin)
			rec := httptest.NewRecorder()
			CORS(tt.allowed, tt.localhost)(next).ServeHTTP(rec, req)
			if got := rec.Header().Get("Access-Control-Allow-Origin"); got != tt.wantAllowOrigin {
				t.Errorf("Allow-Origin = %q, want %q", got, tt.wantAllowOrigin)
			}
			if rec.Header().Get("Vary") != "Origin" {
				t.Error("missing Vary: Origin")
			}
		})
	}

	// Preflights stop at the middleware
	req := httptest.NewRequest(http.MethodOptions, "/", nil)
	req.Header.Set("Origin", "https://portal.example.edu")
	req.Header.Set("Access-Control-Request-Method", "POST")
	rec := httptest.NewRecorder()
	CORS([]string{"https://portal.example.edu"}, false)(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		t.Error("preflight reached the handler")
	})).ServeHTTP(rec, req)
	if rec.Code != http.StatusNoContent || rec.Header().Get("Access-Control-Allow-Methods") == "" {
		t.Errorf("preflight: %d %v", rec.Code, rec.Header())
	}
}

func TestSecurityHeaders(t *testing.T) {
	next := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {})
	for _, hsts := range []bool{false, true} {
		rec := httptest.NewRecorder()
		SecurityHeaders(hsts)(next).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
		for _, h := range []string{"X-Content-Type-Options", "X-Frame-Options", "Referrer-Policy", "Content-Security-Policy"} {
			if rec.Header().Get(h) == "" {
				t.Errorf("hsts=%v: %s missing", hsts, h)
			}
		}
		if got := rec.Header().Get("Strict-Transport-Security") != ""; got != hsts {
			t.Errorf("hsts=%v: Strict-Transport-Security present = %v", hsts, got)
		}
	}
}

func TestClientIP(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.RemoteAddr = "203.0.113.9:5555"
	req.Header.Set("X-Forwarded-For", "6.6.6.6, 198.51.100.4")
	if got := ClientIP(req, false); got != "203.0.113.9" {
		t.Errorf("untrusted proxy: %q", got)
	}
	// The proxy's own entry, not what the client claimed before it
	if got := ClientIP(req, true); got != "198.51.100.4" {
		t.Errorf("trusted proxy: %q", got)
	}
	req.Header.Set("X-Forwarded-For", "not-an-ip")
	if got := ClientIP(req, true); got != "203.0.113.9" {
		t.Errorf("garbage header: %q", got)
	}
}

func TestDecodeBody(t *testing.T) {
	var dest struct{ Name string }
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"name":"`+strings.Repeat("x", 100)+`"}`))
	if DecodeBody(rec, req, 32, &dest) || rec.Code != http.StatusRequestEntityTooLarge {
		t.Errorf("oversized body: status %d", rec.Code)
	}
	rec = httptest.NewRecorder()
	if DecodeBody(rec, httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{`)), 1024, &dest) || rec.Code != http.StatusBadRequest {
		t.Errorf("malformed body: status %d", rec.Code)
	}
	rec = httptest.NewRecorder()
	if !DecodeBody(rec, httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"name":"ok"}`)), 1024, &dest) || dest.Name != "ok" {
		t.Errorf("valid body: %+v", dest)
	}
}

func TestWriteErrorIsJSON(t *testing.T) {
	rec := httptest.NewRecorder()
	WriteError(rec, http.StatusBadRequest, `quote " and \ backslash`)
	if rec.Header().Get("Content-Type") != "application/json" {
		t.Errorf("Content-Type = %q", rec.Header().Get("Content-Type"))
	}
	if want := `{"error":"quote \" and \\ backslash"}` + "\n"; rec.Body.String() != want {
		t.Errorf("body = %q, want %q", rec.Body.String(), want)
	}
}
