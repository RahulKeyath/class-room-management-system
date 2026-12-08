package auth

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/RahulKeyath/class-room-management-system/backend/internal/db"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/rbac"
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

func TestLoginRequiresAnInstitution(t *testing.T) {
	// Refused before the service is reached: the handler has none
	h := &Handler{throttle: NewLoginThrottle()}
	for name, body := range map[string]string{
		"no institution":       `{"email":"e.vance@northgate.edu","password":"Admin#2026"}`,
		"institution zero":     `{"institution_id":0,"email":"e.vance@northgate.edu","password":"Admin#2026"}`,
		"negative institution": `{"institution_id":-4,"email":"e.vance@northgate.edu","password":"Admin#2026"}`,
		"blank email":          `{"institution_id":1,"email":"   ","password":"Admin#2026"}`,
		"no password":          `{"institution_id":1,"email":"e.vance@northgate.edu"}`,
		"institution as text":  `{"institution_id":"1","email":"e.vance@northgate.edu","password":"Admin#2026"}`,
	} {
		t.Run(name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			h.Login(rec, httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", strings.NewReader(body)))
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("status = %d, want 400 (body %s)", rec.Code, rec.Body)
			}
			var res map[string]string
			if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil || res["error"] == "" {
				t.Fatalf("body = %s", rec.Body)
			}
		})
	}
}

func TestServiceLoginWithoutAnInstitutionIsInvalidCredentials(t *testing.T) {
	// No queries: an unnamed institution is refused before any lookup
	s := &Service{}
	for _, id := range []int32{0, -1} {
		if _, err := s.Login(context.Background(), id, "e.vance@northgate.edu", "Admin#2026"); !errors.Is(err, ErrInvalidCredentials) {
			t.Errorf("institution %d: %v, want ErrInvalidCredentials", id, err)
		}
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
	return db.GetUserSessionRow{
		InstitutionID: pgtype.Int4{Int32: 3, Valid: true}, RoleID: pgtype.Int4{Int32: 11, Valid: true},
		Role: "admin", Status: statusActive, TokenVersion: version, RoleStatus: statusActive,
	}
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

func TestValidateSessionRefusesWhatTheAccountNoLongerHolds(t *testing.T) {
	for name, mutate := range map[string]func(*db.GetUserSessionRow){
		"suspended account":     func(s *db.GetUserSessionRow) { s.Status = "suspended" },
		"deactivated role":      func(s *db.GetUserSessionRow) { s.RoleStatus = "inactive" },
		"another role":          func(s *db.GetUserSessionRow) { s.RoleID = pgtype.Int4{Int32: 12, Valid: true} },
		"no role":               func(s *db.GetUserSessionRow) { s.RoleID = pgtype.Int4{} },
		"renamed role key":      func(s *db.GetUserSessionRow) { s.Role = "principal" },
		"another institution":   func(s *db.GetUserSessionRow) { s.InstitutionID = pgtype.Int4{Int32: 4, Valid: true} },
		"revoked tokens":        func(s *db.GetUserSessionRow) { s.TokenVersion = 1 },
		"institution forgotten": func(s *db.GetUserSessionRow) { s.InstitutionID = pgtype.Int4{} },
	} {
		t.Run(name, func(t *testing.T) {
			session := activeSession(0)
			mutate(&session)
			s := cacheService(func(context.Context, int64) (db.GetUserSessionRow, error) { return session, nil })
			claims := testClaims()
			if err := s.ValidateSession(context.Background(), &claims); !errors.Is(err, ErrSessionRevoked) {
				t.Fatalf("ValidateSession = %v, want ErrSessionRevoked", err)
			}
		})
	}
	s := cacheService(func(context.Context, int64) (db.GetUserSessionRow, error) { return activeSession(0), nil })
	claims := testClaims()
	if err := s.ValidateSession(context.Background(), &claims); err != nil {
		t.Fatalf("matching session refused: %v", err)
	}
}

// roleService is a Service whose role reads are load, counted.
func roleService(load func(roleID, institutionID int32) (db.GetRoleWithPermissionsByIDRow, error)) (*Service, *atomic.Int32) {
	var reads atomic.Int32
	s := cacheService(nil)
	s.roles = make(map[int32]cachedRole)
	s.loadRole = func(_ context.Context, roleID, institutionID int32) (db.GetRoleWithPermissionsByIDRow, error) {
		reads.Add(1)
		return load(roleID, institutionID)
	}
	return s, &reads
}

func roleRow(status string, perms ...string) db.GetRoleWithPermissionsByIDRow {
	return db.GetRoleWithPermissionsByIDRow{ID: 11, InstitutionID: 3, Slug: "exam_coordinator", Status: status, Permissions: perms}
}

func TestRolePermissionsAreCachedPerRoleAndInvalidated(t *testing.T) {
	var perms atomic.Value
	perms.Store([]string{"attendance.mark", "attendance.view"})
	s, reads := roleService(func(roleID, institutionID int32) (db.GetRoleWithPermissionsByIDRow, error) {
		return roleRow(statusActive, perms.Load().([]string)...), nil
	})
	ctx := context.Background()

	// Every account of the role is answered from one read
	for range 100 {
		got, err := s.RolePermissions(ctx, 3, 11)
		if err != nil || !got.Has(rbac.AttendanceMark) {
			t.Fatalf("RolePermissions = %v, %v", got, err)
		}
	}
	if n := reads.Load(); n != 1 {
		t.Fatalf("%d reads for 100 requests of one role, want 1", n)
	}

	// An edit invalidates the role: the very next request sees the new grants
	perms.Store([]string{"attendance.view"})
	s.InvalidateRole(11)
	got, err := s.RolePermissions(ctx, 3, 11)
	if err != nil || got.Has(rbac.AttendanceMark) || !got.Has(rbac.AttendanceView) {
		t.Fatalf("after the edit: %v, %v", got.Slice(), err)
	}
	if n := reads.Load(); n != 2 {
		t.Errorf("%d reads, want the role read again once", n)
	}

	// The cache expires on its own too, for edits made by another replica
	clock := time.Now()
	s.now = func() time.Time { return clock }
	s.InvalidateAllRoles()
	_, _ = s.RolePermissions(ctx, 3, 11)
	clock = clock.Add(roleCacheTTL)
	_, _ = s.RolePermissions(ctx, 3, 11)
	if n := reads.Load(); n != 4 {
		t.Errorf("%d reads, want a re-read once the entry expired", n)
	}
}

func TestRolePermissionsRefuseAnInactiveOrForeignRole(t *testing.T) {
	ctx := context.Background()
	s, _ := roleService(func(int32, int32) (db.GetRoleWithPermissionsByIDRow, error) {
		return roleRow("inactive", "system.roles"), nil
	})
	if _, err := s.RolePermissions(ctx, 3, 11); !errors.Is(err, ErrSessionRevoked) {
		t.Errorf("inactive role: %v, want ErrSessionRevoked", err)
	}

	s, _ = roleService(func(int32, int32) (db.GetRoleWithPermissionsByIDRow, error) {
		return db.GetRoleWithPermissionsByIDRow{}, pgx.ErrNoRows
	})
	if _, err := s.RolePermissions(ctx, 3, 11); !errors.Is(err, ErrSessionRevoked) {
		t.Errorf("missing role: %v, want ErrSessionRevoked", err)
	}

	// A role cached for one institution is never served to a token naming another
	s, reads := roleService(func(_, institutionID int32) (db.GetRoleWithPermissionsByIDRow, error) {
		if institutionID != 3 {
			return db.GetRoleWithPermissionsByIDRow{}, pgx.ErrNoRows
		}
		return roleRow(statusActive, "system.roles"), nil
	})
	if _, err := s.RolePermissions(ctx, 3, 11); err != nil {
		t.Fatalf("own role: %v", err)
	}
	if _, err := s.RolePermissions(ctx, 4, 11); !errors.Is(err, ErrSessionRevoked) {
		t.Errorf("another institution's token: %v, want ErrSessionRevoked", err)
	}
	if n := reads.Load(); n != 2 {
		t.Errorf("%d reads, want the foreign request read apart", n)
	}

	// A failing read is an error, not a refusal, and is not cached
	s, _ = roleService(func(int32, int32) (db.GetRoleWithPermissionsByIDRow, error) {
		return db.GetRoleWithPermissionsByIDRow{}, errors.New("database down")
	})
	if _, err := s.RolePermissions(ctx, 3, 11); err == nil || errors.Is(err, ErrSessionRevoked) {
		t.Errorf("failed read: %v, want an error other than ErrSessionRevoked", err)
	}
}

func TestRoleInvalidationIsNotUndoneByAReadUnderWay(t *testing.T) {
	var current atomic.Value
	current.Store([]string{"attendance.mark"})
	firstRead, release := make(chan struct{}), make(chan struct{})
	var reads atomic.Int32
	s, _ := roleService(func(int32, int32) (db.GetRoleWithPermissionsByIDRow, error) {
		// The first read sees the grants from before the edit, late
		perms := current.Load().([]string)
		if reads.Add(1) == 1 {
			close(firstRead)
			<-release
		}
		return roleRow(statusActive, perms...), nil
	})
	ctx := context.Background()
	go func() { _, _ = s.RolePermissions(ctx, 3, 11) }()
	<-firstRead

	current.Store([]string{})
	s.InvalidateRole(11)
	got, err := s.RolePermissions(ctx, 3, 11)
	if err != nil || got.Has(rbac.AttendanceMark) {
		t.Fatalf("request after the edit: %v, %v; it joined the stale read", got.Slice(), err)
	}
	close(release)
	time.Sleep(20 * time.Millisecond)
	if got, _ := s.RolePermissions(ctx, 3, 11); got.Has(rbac.AttendanceMark) {
		t.Fatal("the stale read was cached when it landed")
	}
}

func TestRolePermissionsCoalesceConcurrentMisses(t *testing.T) {
	release := make(chan struct{})
	s, reads := roleService(func(int32, int32) (db.GetRoleWithPermissionsByIDRow, error) {
		<-release
		return roleRow(statusActive, "attendance.view"), nil
	})
	var wg sync.WaitGroup
	for range 64 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := s.RolePermissions(context.Background(), 3, 11); err != nil {
				t.Errorf("RolePermissions: %v", err)
			}
		}()
	}
	time.Sleep(50 * time.Millisecond)
	close(release)
	wg.Wait()
	if n := reads.Load(); n != 1 {
		t.Errorf("%d reads for 64 concurrent requests, want 1", n)
	}
}

// fakeValidator answers every session as valid, with fixed grants.
type fakeValidator struct {
	perms rbac.Set
	err   error
}

func (f fakeValidator) ValidateSession(context.Context, *Claims) error { return nil }
func (f fakeValidator) RolePermissions(context.Context, int32, int32) (rbac.Set, error) {
	return f.perms, f.err
}

func TestAuthMiddlewareAttachesPermissions(t *testing.T) {
	token, err := GenerateToken(testClaims(), testSecret)
	if err != nil {
		t.Fatalf("GenerateToken: %v", err)
	}
	serve := func(opts ...Option) (int, rbac.Set, int32) {
		var perms rbac.Set
		var roleID int32
		h := AuthMiddleware(testSecret, opts...)(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
			perms, _ = PermissionsFromContext(r.Context())
			roleID, _ = RoleIDFromContext(r.Context())
		}))
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		req.Header.Set("Authorization", "Bearer "+token)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec.Code, perms, roleID
	}

	code, perms, roleID := serve(WithSessionValidator(fakeValidator{perms: rbac.Of(rbac.StudentsView)}))
	if code != http.StatusOK || !perms.Has(rbac.StudentsView) || roleID != 11 {
		t.Errorf("validated: %d %v role %d", code, perms.Slice(), roleID)
	}
	// Without a validator or static grants, a request is authenticated but granted nothing
	code, perms, _ = serve()
	if code != http.StatusOK || perms == nil || len(perms) != 0 {
		t.Errorf("no validator: %d %v, want an empty, non-nil set", code, perms)
	}
	code, perms, _ = serve(WithStaticPermissions(rbac.SystemRoles))
	if code != http.StatusOK || !perms.Has(rbac.SystemRoles) {
		t.Errorf("static: %d %v", code, perms.Slice())
	}
	// A role that is gone or inactive signs the token out; a failed read is a 503
	if code, _, _ := serve(WithSessionValidator(fakeValidator{err: ErrSessionRevoked})); code != http.StatusUnauthorized {
		t.Errorf("revoked role: %d, want 401", code)
	}
	if code, _, _ := serve(WithSessionValidator(fakeValidator{err: errors.New("down")})); code != http.StatusServiceUnavailable {
		t.Errorf("failed read: %d, want 503", code)
	}
}

func TestGetProfileRefusesAnAccountThatCannotSignIn(t *testing.T) {
	valid := db.GetUserByIDRow{
		ID: 7, InstitutionID: pgtype.Int4{Int32: 3, Valid: true}, RoleID: pgtype.Int4{Int32: 11, Valid: true},
		Role: "teacher", Status: statusActive,
	}
	for name, mutate := range map[string]func(*db.GetUserByIDRow){
		"no role":        func(u *db.GetUserByIDRow) { u.RoleID = pgtype.Int4{} },
		"no institution": func(u *db.GetUserByIDRow) { u.InstitutionID = pgtype.Int4{} },
		"inactive":       func(u *db.GetUserByIDRow) { u.Status = "inactive" },
		"suspended":      func(u *db.GetUserByIDRow) { u.Status = "suspended" },
	} {
		t.Run(name, func(t *testing.T) {
			row := valid
			mutate(&row)
			// Refused before anything else is read: the service has no queries
			s := &Service{loadUser: func(context.Context, int64) (db.GetUserByIDRow, error) { return row, nil }}
			if _, err := s.GetProfile(context.Background(), 7); !errors.Is(err, ErrUserNotFound) {
				t.Fatalf("GetProfile = %v, want ErrUserNotFound", err)
			}
		})
	}
	s := &Service{loadUser: func(context.Context, int64) (db.GetUserByIDRow, error) { return db.GetUserByIDRow{}, pgx.ErrNoRows }}
	if _, err := s.GetProfile(context.Background(), 7); !errors.Is(err, ErrUserNotFound) {
		t.Fatalf("missing account: %v, want ErrUserNotFound", err)
	}
}
