package auth

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/RahulKeyath/class-room-management-system/backend/internal/db"
)

const testSecret = "test-secret"

func testClaims() Claims {
	return Claims{UserID: 7, InstitutionID: 3, RoleID: 11, RoleSlug: "admin", Email: "e.vance@northgate.edu"}
}

func signClaims(t *testing.T, method jwt.SigningMethod, key any, claims Claims) string {
	t.Helper()
	signed, err := jwt.NewWithClaims(method, claims).SignedString(key)
	if err != nil {
		t.Fatalf("sign token: %v", err)
	}
	return signed
}

func TestPasswordHashRoundTrip(t *testing.T) {
	hash, err := HashPassword("Admin#2026")
	if err != nil {
		t.Fatalf("HashPassword: %v", err)
	}
	if !VerifyPassword("Admin#2026", hash) {
		t.Error("correct password was rejected")
	}
	if VerifyPassword("admin#2026", hash) {
		t.Error("wrong password was accepted")
	}
	if VerifyPassword("Admin#2026", "") {
		t.Error("empty hash was accepted")
	}
}

func TestTokenRoundTrip(t *testing.T) {
	token, err := GenerateToken(testClaims(), testSecret)
	if err != nil {
		t.Fatalf("GenerateToken: %v", err)
	}
	claims, err := ParseToken(token, testSecret)
	if err != nil {
		t.Fatalf("ParseToken: %v", err)
	}
	want := testClaims()
	if claims.UserID != want.UserID || claims.InstitutionID != want.InstitutionID ||
		claims.RoleID != want.RoleID || claims.RoleSlug != want.RoleSlug || claims.Email != want.Email {
		t.Errorf("claims = %+v, want %+v", claims, want)
	}
}

func TestParseTokenRejects(t *testing.T) {
	valid, err := GenerateToken(testClaims(), testSecret)
	if err != nil {
		t.Fatalf("GenerateToken: %v", err)
	}

	expired := testClaims()
	expired.ExpiresAt = jwt.NewNumericDate(time.Now().Add(-time.Minute))

	future := jwt.RegisteredClaims{ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Hour))}
	wrongAlg := testClaims()
	wrongAlg.RegisteredClaims = future

	tests := map[string]string{
		"garbage":      "not-a-token",
		"tampered":     valid + "x",
		"wrong secret": signClaims(t, jwt.SigningMethodHS256, []byte("other-secret"), withExpiry(testClaims())),
		"expired":      signClaims(t, jwt.SigningMethodHS256, []byte(testSecret), expired),
		"no expiry":    signClaims(t, jwt.SigningMethodHS256, []byte(testSecret), testClaims()),
		"wrong alg":    signClaims(t, jwt.SigningMethodHS512, []byte(testSecret), wrongAlg),
		"alg none":     signClaims(t, jwt.SigningMethodNone, jwt.UnsafeAllowNoneSignatureType, withExpiry(testClaims())),
	}
	for name, token := range tests {
		t.Run(name, func(t *testing.T) {
			if _, err := ParseToken(token, testSecret); err == nil {
				t.Error("token was accepted")
			}
		})
	}
}

func withExpiry(c Claims) Claims {
	c.ExpiresAt = jwt.NewNumericDate(time.Now().Add(time.Hour))
	return c
}

func TestAuthMiddlewareRejects(t *testing.T) {
	handler := AuthMiddleware(testSecret)(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		t.Error("next handler was called")
	}))

	for name, header := range map[string]string{
		"missing":      "",
		"wrong scheme": "Basic abc",
		"no token":     "Bearer",
		"invalid":      "Bearer not-a-token",
	} {
		t.Run(name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/", nil)
			if header != "" {
				req.Header.Set("Authorization", header)
			}
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)
			if rec.Code != http.StatusUnauthorized {
				t.Errorf("status = %d, want 401", rec.Code)
			}
		})
	}
}

func TestAuthMiddlewareAttachesIdentity(t *testing.T) {
	token, err := GenerateToken(testClaims(), testSecret)
	if err != nil {
		t.Fatalf("GenerateToken: %v", err)
	}

	called := false
	handler := AuthMiddleware(testSecret)(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		called = true
		if id, ok := UserIDFromContext(r.Context()); !ok || id != 7 {
			t.Errorf("user id = %d, %v", id, ok)
		}
		if id, ok := InstitutionIDFromContext(r.Context()); !ok || id != 3 {
			t.Errorf("institution id = %d, %v", id, ok)
		}
		if slug, ok := RoleSlugFromContext(r.Context()); !ok || slug != "admin" {
			t.Errorf("role slug = %q, %v", slug, ok)
		}
	}))

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if !called || rec.Code != http.StatusOK {
		t.Errorf("called = %v, status = %d", called, rec.Code)
	}
}

// cacheService is a Service whose account reads are load, and nothing else.
func cacheService(load func(ctx context.Context, userID int64) (db.GetUserSessionRow, error)) *Service {
	return &Service{
		sessions:    make(map[int64]cachedSession),
		maxSessions: maxCachedSessions,
		loadSession: load,
		now:         time.Now,
	}
}

func activeSession(version int32) db.GetUserSessionRow {
	return db.GetUserSessionRow{InstitutionID: pgtype.Int4{Int32: 3, Valid: true}, Role: "admin", Status: statusActive, TokenVersion: version}
}

func TestValidateSessionCoalescesConcurrentMisses(t *testing.T) {
	var reads atomic.Int32
	release := make(chan struct{})
	s := cacheService(func(ctx context.Context, _ int64) (db.GetUserSessionRow, error) {
		reads.Add(1)
		<-release
		return activeSession(0), nil
	})

	const requests = 64
	claims := testClaims()
	errs := make(chan error, requests)
	var wg sync.WaitGroup
	for range requests {
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs <- s.ValidateSession(context.Background(), &claims)
		}()
	}
	// Let the requests pile up on the first read before it answers
	time.Sleep(50 * time.Millisecond)
	close(release)
	wg.Wait()
	close(errs)

	for err := range errs {
		if err != nil {
			t.Fatalf("ValidateSession: %v", err)
		}
	}
	// Requests that arrived after the read finished were answered from the cache
	if n := reads.Load(); n != 1 {
		t.Errorf("%d database reads for %d concurrent requests, want 1", n, requests)
	}
}

func TestSessionReadOutlivesACancelledRequest(t *testing.T) {
	release := make(chan struct{})
	var readErr atomic.Value
	s := cacheService(func(ctx context.Context, _ int64) (db.GetUserSessionRow, error) {
		<-release
		readErr.Store(fmt.Sprint(ctx.Err()))
		return activeSession(0), nil
	})

	ctx, cancel := context.WithCancel(context.Background())
	claims := testClaims()
	done := make(chan error, 1)
	go func() { done <- s.ValidateSession(ctx, &claims) }()
	time.Sleep(20 * time.Millisecond)
	// The first request gives up while others may be waiting on its read
	cancel()
	close(release)
	if err := <-done; err != nil {
		t.Fatalf("ValidateSession: %v", err)
	}
	if got := readErr.Load(); got != "<nil>" {
		t.Errorf("shared read saw context error %v, want none", got)
	}
}

func TestRevocationIsNotUndoneByAReadUnderWay(t *testing.T) {
	var version atomic.Int32 // the account's token version in the "database"
	firstRead := make(chan struct{})
	release := make(chan struct{})
	var reads atomic.Int32
	s := cacheService(func(ctx context.Context, _ int64) (db.GetUserSessionRow, error) {
		// The first read sees the version from before the revocation, late
		v := version.Load()
		if reads.Add(1) == 1 {
			close(firstRead)
			<-release
		}
		return activeSession(v), nil
	})

	claims := testClaims() // TokenVersion 0
	inFlight := make(chan error, 1)
	go func() { inFlight <- s.ValidateSession(context.Background(), &claims) }()
	<-firstRead

	// Revoke: the database moves to version 1, then the cache forgets the account
	version.Store(1)
	s.dropSession(claims.UserID)

	// A request after the revocation does not join the read under way
	if err := s.ValidateSession(context.Background(), &claims); !errors.Is(err, ErrSessionRevoked) {
		t.Fatalf("request after revocation: %v, want ErrSessionRevoked", err)
	}
	close(release)
	if err := <-inFlight; err != nil {
		t.Fatalf("request concurrent with the revocation: %v", err)
	}
	// Nor is the stale read cached when it lands
	if err := s.ValidateSession(context.Background(), &claims); !errors.Is(err, ErrSessionRevoked) {
		t.Errorf("request after the stale read landed: %v, want ErrSessionRevoked", err)
	}
	fresh := claims
	fresh.TokenVersion = 1
	if err := s.ValidateSession(context.Background(), &fresh); err != nil {
		t.Errorf("token issued after the revocation: %v", err)
	}
}

func TestSessionCacheEvictsATenthAtCapacity(t *testing.T) {
	s := cacheService(nil)
	s.maxSessions = 100
	for id := range int64(100) {
		s.cache(id, activeSession(0), 0)
	}
	s.cache(1000, activeSession(0), 0)

	// Not emptied: a tenth made room for the newcomer, the rest were kept
	if n := len(s.sessions); n != 91 {
		t.Errorf("%d cached sessions after one past capacity, want 91", n)
	}
	if _, ok := s.sessions[1000]; !ok {
		t.Error("the new session was not cached")
	}
	// Refreshing an account already cached evicts nothing
	s.cache(1000, activeSession(1), 0)
	if n := len(s.sessions); n != 91 {
		t.Errorf("%d cached sessions after a refresh, want 91", n)
	}
}

func TestSessionCacheDropsExpiredEntriesFirst(t *testing.T) {
	start := time.Date(2026, time.November, 27, 8, 0, 0, 0, time.UTC)
	clock := start
	s := cacheService(nil)
	s.now = func() time.Time { return clock }
	s.maxSessions = 100

	for id := range int64(30) {
		s.cache(id, activeSession(0), 0)
	}
	clock = start.Add(sessionTTL) // the first 30 expire now
	for id := int64(30); id < 100; id++ {
		s.cache(id, activeSession(0), 0)
	}
	s.cache(1000, activeSession(0), 0)

	if n := len(s.sessions); n != 71 {
		t.Errorf("%d cached sessions, want the 70 live ones and the newcomer", n)
	}
	for id := int64(30); id < 100; id++ {
		if _, ok := s.sessions[id]; !ok {
			t.Fatalf("live session %d was evicted while expired ones could go", id)
		}
	}
}
