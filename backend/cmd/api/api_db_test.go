package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"

	"github.com/RahulKeyath/class-room-management-system/backend/internal/auth"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/config"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/role"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/tenant"
	schema "github.com/RahulKeyath/class-room-management-system/backend/sql"
)

const testSecret = "api-test-secret-that-is-long-enough"

// These tests drive the real router against TEST_DATABASE_URL. Requests are
// served through a pool that connects as crm_app (with SET ROLE), so row-level
// security binds exactly as in production; fixtures are made, and cleaned up,
// over a second pool as the owner.

type env struct {
	owner   *pgxpool.Pool // fixtures, bypasses row-level security
	handler http.Handler
	cfg     config.Config
	app     *app
}

var remoteSeq atomic.Int64

func newEnv(t *testing.T, mutate ...func(*config.Config)) *env {
	t.Helper()
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL is not set")
	}
	ctx := context.Background()
	owner, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(owner.Close)

	goose.SetBaseFS(schema.Migrations)
	if err := goose.SetDialect("postgres"); err != nil {
		t.Fatalf("goose dialect: %v", err)
	}
	sqlDB := stdlib.OpenDBFromPool(owner)
	if err := goose.Up(sqlDB, "schema"); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	sqlDB.Close()
	// Startup seeds the permission catalog; role fixtures grant from it
	if err := role.NewService(owner).SeedPermissions(ctx); err != nil {
		t.Fatalf("seed permissions: %v", err)
	}

	appCfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		t.Fatalf("parse url: %v", err)
	}
	appCfg.MaxConns = 4
	appCfg.AfterConnect = func(ctx context.Context, conn *pgx.Conn) error {
		_, err := conn.Exec(ctx, "SET ROLE crm_app")
		return err
	}
	tenant.ConfigurePool(appCfg)
	appPool, err := pgxpool.NewWithConfig(ctx, appCfg)
	if err != nil {
		t.Fatalf("connect as crm_app: %v", err)
	}
	t.Cleanup(appPool.Close)

	cfg := config.Config{
		Env:                   "development",
		JWTSecret:             testSecret,
		AllowSelfRegistration: true,
		DBMaxConns:            4,
		RequestTimeout:        10 * time.Second,
	}
	for _, m := range mutate {
		m(&cfg)
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	a := newApp(cfg, appPool, logger)
	// Before the pool closes (cleanups run last first)
	t.Cleanup(func() { _ = a.auditWriter.Close(context.Background()) })
	return &env{owner: owner, handler: a.router(), cfg: cfg, app: a}
}

// school is a throwaway institution with the default roles and one account per role.
type school struct {
	id       int32
	domain   string
	accounts map[string]int64 // role slug -> user id
	roleIDs  map[string]int32 // role slug -> role id
}

func (e *env) newSchool(t *testing.T) school {
	t.Helper()
	ctx := tenant.System(context.Background())
	tag := fmt.Sprintf("api%d", time.Now().UnixNano())
	s := school{domain: tag + ".test", accounts: map[string]int64{}, roleIDs: map[string]int32{}}
	if err := e.owner.QueryRow(ctx, `
		INSERT INTO institutions (name, short_name, code, type, city, campus, domain, established)
		VALUES ($1, $1, $1, 'University', 'Test', 'Main', $2, 2000) RETURNING id`, tag, s.domain).Scan(&s.id); err != nil {
		t.Fatalf("fixture institution: %v", err)
	}
	t.Cleanup(func() { e.dropSchool(t, s.id) })

	tx, err := e.owner.Begin(ctx)
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	defer tx.Rollback(ctx)
	if err := role.NewService(e.owner).SeedInstitutionRoles(ctx, tx, s.id); err != nil {
		t.Fatalf("seed roles: %v", err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatalf("commit: %v", err)
	}
	rows, err := e.owner.Query(ctx, `SELECT slug, id FROM roles WHERE institution_id = $1`, s.id)
	if err != nil {
		t.Fatalf("roles: %v", err)
	}
	for rows.Next() {
		var slug string
		var id int32
		if err := rows.Scan(&slug, &id); err != nil {
			t.Fatalf("scan role: %v", err)
		}
		s.roleIDs[slug] = id
	}
	rows.Close()

	for _, slug := range []string{"admin", "teacher", "student", "staff", "parent"} {
		var id int64
		if err := e.owner.QueryRow(ctx, `
			INSERT INTO users (institution_id, role_id, email, full_name, role, status)
			VALUES ($1, $2, $3, $4, $5, 'active') RETURNING id`,
			s.id, s.roleIDs[slug], slug+"@"+s.domain, "Test "+slug, slug).Scan(&id); err != nil {
			t.Fatalf("fixture %s: %v", slug, err)
		}
		s.accounts[slug] = id
	}
	return s
}

func (e *env) dropSchool(t *testing.T, id int32) {
	ctx := context.Background()
	// Accounts hold their role with ON DELETE RESTRICT, so they go first
	if _, err := e.owner.Exec(ctx, "DELETE FROM users WHERE institution_id = $1", id); err != nil {
		t.Errorf("cleanup users: %v", err)
	}
	if _, err := e.owner.Exec(ctx, "DELETE FROM institutions WHERE id = $1", id); err != nil {
		t.Errorf("cleanup institution: %v", err)
	}
}

func (s school) token(t *testing.T, slug string) string {
	t.Helper()
	token, err := auth.GenerateToken(auth.Claims{
		UserID:        s.accounts[slug],
		InstitutionID: s.id,
		RoleID:        s.roleIDs[slug],
		RoleSlug:      slug,
		Email:         slug + "@" + s.domain,
		TokenVersion:  1,
	}, testSecret)
	if err != nil {
		t.Fatalf("token: %v", err)
	}
	return token
}

type response struct {
	status int
	header http.Header
	body   []byte
}

func (r response) decode(t *testing.T, v any) {
	t.Helper()
	if err := json.Unmarshal(r.body, v); err != nil {
		t.Fatalf("decode %s: %v", r.body, err)
	}
}

func (e *env) do(t *testing.T, method, path, token string, body any) response {
	t.Helper()
	var reader io.Reader
	if body != nil {
		buf, err := json.Marshal(body)
		if err != nil {
			t.Fatalf("encode: %v", err)
		}
		reader = bytes.NewReader(buf)
	}
	req := httptest.NewRequest(method, path, reader)
	// A distinct address per request keeps the per-address rate limits out of the way
	req.RemoteAddr = fmt.Sprintf("10.%d.%d.%d:4000", remoteSeq.Add(1)%250, remoteSeq.Load()%250, remoteSeq.Load()%200+1)
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	rec := httptest.NewRecorder()
	e.handler.ServeHTTP(rec, req)
	return response{status: rec.Code, header: rec.Header(), body: rec.Body.Bytes()}
}

func expect(t *testing.T, got response, want int, what string) {
	t.Helper()
	if got.status != want {
		t.Fatalf("%s: status = %d, want %d (body %s)", what, got.status, want, got.body)
	}
}

func TestRoleEndpointsRequireAuthentication(t *testing.T) {
	e := newEnv(t)
	for _, rt := range []struct{ method, path string }{
		{http.MethodGet, "/api/v1/institutional-roles"},
		{http.MethodPost, "/api/v1/institutional-roles"},
		{http.MethodPut, "/api/v1/institutional-roles/1"},
		{http.MethodDelete, "/api/v1/institutional-roles/1"},
		{http.MethodGet, "/api/v1/departments"},
		{http.MethodPost, "/api/v1/departments"},
		{http.MethodPut, "/api/v1/departments/Academics"},
		{http.MethodDelete, "/api/v1/departments/Academics"},
		{http.MethodGet, "/api/v1/permissions"},
	} {
		expect(t, e.do(t, rt.method, rt.path, "", nil), http.StatusUnauthorized, rt.method+" "+rt.path)
	}
	// The global seed endpoint and the legacy role list are gone
	expect(t, e.do(t, http.MethodPost, "/api/v1/permissions/seed", "", nil), http.StatusUnauthorized, "seed (auth first)")
	s := e.newSchool(t)
	expect(t, e.do(t, http.MethodPost, "/api/v1/permissions/seed", s.token(t, "admin"), nil), http.StatusNotFound, "seed")
	expect(t, e.do(t, http.MethodGet, "/api/v1/roles", s.token(t, "admin"), nil), http.StatusNotFound, "legacy roles")
}

func TestRoleMutationsAreAdminOnly(t *testing.T) {
	e := newEnv(t)
	s := e.newSchool(t)
	examID := s.roleIDs["exam_coordinator"]
	for _, slug := range []string{"teacher", "student", "staff", "parent"} {
		token := s.token(t, slug)
		expect(t, e.do(t, http.MethodPost, "/api/v1/institutional-roles", token, role.RoleRequest{Name: "Sneaky"}), http.StatusForbidden, slug+" create role")
		expect(t, e.do(t, http.MethodPut, fmt.Sprintf("/api/v1/institutional-roles/%d", examID), token, role.RoleRequest{Name: "Sneaky"}), http.StatusForbidden, slug+" update role")
		expect(t, e.do(t, http.MethodDelete, fmt.Sprintf("/api/v1/institutional-roles/%d", examID), token, nil), http.StatusForbidden, slug+" delete role")
		expect(t, e.do(t, http.MethodPost, "/api/v1/departments", token, role.DepartmentRequest{Name: "Sneaky"}), http.StatusForbidden, slug+" create department")
		expect(t, e.do(t, http.MethodPut, "/api/v1/departments/Academics", token, role.DepartmentRequest{Name: "Sneaky"}), http.StatusForbidden, slug+" rename department")
		expect(t, e.do(t, http.MethodDelete, "/api/v1/departments/Academics", token, nil), http.StatusForbidden, slug+" delete department")
	}
	// Staff read the role list (with permissions); the other non-admin roles cannot
	expect(t, e.do(t, http.MethodGet, "/api/v1/institutional-roles", s.token(t, "staff"), nil), http.StatusOK, "staff list")
	for _, slug := range []string{"teacher", "student", "parent"} {
		expect(t, e.do(t, http.MethodGet, "/api/v1/institutional-roles", s.token(t, slug), nil), http.StatusForbidden, slug+" list")
	}
}

func TestRolesAreIsolatedByInstitution(t *testing.T) {
	e := newEnv(t)
	a, b := e.newSchool(t), e.newSchool(t)
	adminA := a.token(t, "admin")
	// Every default role starts active, so make one inactive to list
	if _, err := e.owner.Exec(context.Background(), "UPDATE roles SET status = 'inactive' WHERE id = $1", a.roleIDs["exam_coordinator"]); err != nil {
		t.Fatalf("deactivate role: %v", err)
	}

	// A's list is A's roles alone, inactive ones included, whatever the query string says
	res := e.do(t, http.MethodGet, fmt.Sprintf("/api/v1/institutional-roles?institution_id=%d", b.id), adminA, nil)
	expect(t, res, http.StatusOK, "list")
	var roles []role.RoleDetail
	res.decode(t, &roles)
	if len(roles) != len(role.DefaultInitialRoles) {
		t.Fatalf("listed %d roles, want %d", len(roles), len(role.DefaultInitialRoles))
	}
	sawInactive := false
	for _, r := range roles {
		if r.InstitutionID != a.id {
			t.Fatalf("listed role %d of institution %d", r.ID, r.InstitutionID)
		}
		sawInactive = sawInactive || r.Status == "inactive"
	}
	if !sawInactive {
		t.Error("inactive roles are missing from the management list")
	}

	// B's roles and departments are out of A's reach, and untouched
	bExam := b.roleIDs["exam_coordinator"]
	expect(t, e.do(t, http.MethodPut, fmt.Sprintf("/api/v1/institutional-roles/%d", bExam), adminA,
		role.RoleRequest{Name: "Hijacked", Slug: "exam_coordinator"}), http.StatusNotFound, "update B's role")
	expect(t, e.do(t, http.MethodDelete, fmt.Sprintf("/api/v1/institutional-roles/%d", bExam), adminA, nil), http.StatusNotFound, "delete B's role")
	var name string
	if err := e.owner.QueryRow(context.Background(), "SELECT name FROM roles WHERE id = $1", bExam).Scan(&name); err != nil || name != "Exam Coordinator" {
		t.Fatalf("B's role = %q, %v", name, err)
	}

	// Departments are per institution: A renaming and deleting its own leaves B's alone
	expect(t, e.do(t, http.MethodPut, "/api/v1/departments/Academics", adminA, role.DepartmentRequest{Name: "Faculty of Arts"}), http.StatusOK, "rename A's department")
	expect(t, e.do(t, http.MethodDelete, "/api/v1/departments/Operations", adminA, nil), http.StatusNoContent, "delete A's department")
	var bDepartments []string
	res = e.do(t, http.MethodGet, "/api/v1/departments", b.token(t, "admin"), nil)
	expect(t, res, http.StatusOK, "B's departments")
	var depts []role.Department
	res.decode(t, &depts)
	for _, d := range depts {
		bDepartments = append(bDepartments, d.Name)
	}
	if got := strings.Join(bDepartments, ","); !strings.Contains(got, "Academics") || !strings.Contains(got, "Operations") {
		t.Fatalf("B's departments changed: %s", got)
	}

	// The same department name in two institutions is fine
	expect(t, e.do(t, http.MethodPost, "/api/v1/departments", adminA, role.DepartmentRequest{Name: "Robotics"}), http.StatusCreated, "A creates")
	expect(t, e.do(t, http.MethodPost, "/api/v1/departments", b.token(t, "admin"), role.DepartmentRequest{Name: "Robotics"}), http.StatusCreated, "B creates")
	expect(t, e.do(t, http.MethodPost, "/api/v1/departments", adminA, role.DepartmentRequest{Name: "Robotics"}), http.StatusConflict, "A duplicates")
}

func TestRoleRules(t *testing.T) {
	e := newEnv(t)
	s := e.newSchool(t)
	admin := s.token(t, "admin")
	adminRole := fmt.Sprintf("/api/v1/institutional-roles/%d", s.roleIDs["admin"])

	// System roles keep their key, stay active and are never deleted
	expect(t, e.do(t, http.MethodDelete, adminRole, admin, nil), http.StatusConflict, "delete system role")
	expect(t, e.do(t, http.MethodPut, adminRole, admin, role.RoleRequest{Name: "Boss", Slug: "boss"}), http.StatusConflict, "rekey system role")
	expect(t, e.do(t, http.MethodPut, adminRole, admin, role.RoleRequest{Name: "Administrator", Status: "inactive"}), http.StatusConflict, "deactivate system role")

	// The parent role is a system role too: refused as one, not merely as a
	// role its account holds
	parentRole := fmt.Sprintf("/api/v1/institutional-roles/%d", s.roleIDs["parent"])
	for _, c := range []struct {
		what   string
		method string
		body   any
	}{
		{"delete parent role", http.MethodDelete, nil},
		{"rekey parent role", http.MethodPut, role.RoleRequest{Name: "Parent", Slug: "guardian"}},
		{"deactivate parent role", http.MethodPut, role.RoleRequest{Name: "Parent", Status: "inactive"}},
	} {
		res := e.do(t, c.method, parentRole, admin, c.body)
		expect(t, res, http.StatusConflict, c.what)
		if !bytes.Contains(res.body, []byte(role.ErrSystemRole.Error())) {
			t.Errorf("%s: body %s, want the system-role refusal", c.what, res.body)
		}
	}
	// ...but may be renamed; an omitted key keeps the current one
	res := e.do(t, http.MethodPut, adminRole, admin, role.RoleRequest{Name: "Principal's Office", Permissions: []string{"system.roles"}})
	expect(t, res, http.StatusOK, "rename system role")
	var updated role.RoleDetail
	res.decode(t, &updated)
	if updated.Slug != "admin" || updated.Name != "Principal's Office" {
		t.Fatalf("updated = %+v", updated)
	}

	// Validation answers 400 rather than failing in the database
	expect(t, e.do(t, http.MethodPost, "/api/v1/institutional-roles", admin, role.RoleRequest{Name: "Auditor", Permissions: []string{"nope.nothing"}}), http.StatusBadRequest, "unknown permission")
	expect(t, e.do(t, http.MethodPost, "/api/v1/institutional-roles", admin, role.RoleRequest{Name: "Auditor", Slug: "Bad Slug!"}), http.StatusBadRequest, "bad slug")
	expect(t, e.do(t, http.MethodPost, "/api/v1/institutional-roles", admin, role.RoleRequest{Name: "Auditor", Status: "paused"}), http.StatusBadRequest, "bad status")
	expect(t, e.do(t, http.MethodPost, "/api/v1/institutional-roles", admin, role.RoleRequest{Name: strings.Repeat("x", 101)}), http.StatusBadRequest, "long name")

	// A body naming another institution is ignored
	res = e.do(t, http.MethodPost, "/api/v1/institutional-roles", admin, map[string]any{
		"name": "Lab Assistant", "department": "Laboratories", "permissions": []string{"attendance.view"}, "institutionId": 1,
	})
	expect(t, res, http.StatusCreated, "create")
	var created role.RoleDetail
	res.decode(t, &created)
	if created.InstitutionID != s.id || created.Slug != "lab_assistant" || created.DepartmentName != "Laboratories" {
		t.Fatalf("created = %+v", created)
	}
	expect(t, e.do(t, http.MethodPost, "/api/v1/institutional-roles", admin, role.RoleRequest{Name: "Lab Assistant"}), http.StatusConflict, "duplicate key")

	// What the role dialog sends: hex colors, on create and on update
	res = e.do(t, http.MethodPost, "/api/v1/institutional-roles", admin, map[string]any{
		"name": "Librarian", "slug": "librarian", "department": "Academics", "color": "#6366f1",
		"iconName": "ShieldCheck", "status": "active", "permissions": []string{"attendance.view"},
	})
	expect(t, res, http.StatusCreated, "create with hex color")
	var librarian role.RoleDetail
	res.decode(t, &librarian)
	if librarian.Color != "#6366f1" {
		t.Fatalf("created color = %q", librarian.Color)
	}
	res = e.do(t, http.MethodPut, fmt.Sprintf("/api/v1/institutional-roles/%d", librarian.ID), admin, map[string]any{
		"name": "Librarian", "slug": "librarian", "department": "Academics", "color": "#10B981",
		"iconName": "ShieldCheck", "status": "active", "permissions": []string{"attendance.view"},
	})
	expect(t, res, http.StatusOK, "update with hex color")
	var stored string
	if err := e.owner.QueryRow(context.Background(), "SELECT color FROM roles WHERE id = $1", librarian.ID).Scan(&stored); err != nil || stored != "#10b981" {
		t.Fatalf("stored color = %q, %v", stored, err)
	}
	expect(t, e.do(t, http.MethodPut, fmt.Sprintf("/api/v1/institutional-roles/%d", librarian.ID), admin, map[string]any{
		"name": "Librarian", "color": "#12",
	}), http.StatusBadRequest, "invalid hex color")

	// Renaming a department carries its roles with it, atomically
	expect(t, e.do(t, http.MethodPut, "/api/v1/departments/Laboratories", admin, role.DepartmentRequest{Name: "Science Labs"}), http.StatusOK, "rename")
	var dept string
	if err := e.owner.QueryRow(context.Background(), "SELECT department_name FROM roles WHERE id = $1", created.ID).Scan(&dept); err != nil || dept != "Science Labs" {
		t.Fatalf("role department after rename = %q, %v", dept, err)
	}
	expect(t, e.do(t, http.MethodPut, "/api/v1/departments/Nowhere", admin, role.DepartmentRequest{Name: "Elsewhere"}), http.StatusNotFound, "rename missing")
	expect(t, e.do(t, http.MethodPut, "/api/v1/departments/Science%20Labs", admin, role.DepartmentRequest{Name: "Academics"}), http.StatusConflict, "rename onto existing")

	// Deleting a department can hand its roles to another
	expect(t, e.do(t, http.MethodDelete, "/api/v1/departments/Science%20Labs?reassign_to=Academics", admin, nil), http.StatusNoContent, "delete with reassign")
	if err := e.owner.QueryRow(context.Background(), "SELECT department_name FROM roles WHERE id = $1", created.ID).Scan(&dept); err != nil || dept != "Academics" {
		t.Fatalf("role department after reassign = %q, %v", dept, err)
	}
	expect(t, e.do(t, http.MethodDelete, "/api/v1/departments/Academics?reassign_to=Nowhere", admin, nil), http.StatusNotFound, "reassign to missing")

	// A role users hold is not deleted
	if _, err := e.owner.Exec(context.Background(), "UPDATE users SET role_id = $1 WHERE id = $2", created.ID, s.accounts["parent"]); err != nil {
		t.Fatalf("assign role: %v", err)
	}
	expect(t, e.do(t, http.MethodDelete, fmt.Sprintf("/api/v1/institutional-roles/%d", created.ID), admin, nil), http.StatusConflict, "delete held role")
}

// No institution's roles are public: the sign-in screen's role list is gone,
// and with it the names, keys and departments of every institution's roles
func TestRolesAreNotPublic(t *testing.T) {
	e := newEnv(t)
	s := e.newSchool(t)
	for _, token := range []string{"", s.token(t, "admin")} {
		res := e.do(t, http.MethodGet, fmt.Sprintf("/api/v1/institutions/%d/public-roles", s.id), token, nil)
		expect(t, res, http.StatusNotFound, "public roles")
		if bytes.Contains(res.body, []byte("exam_coordinator")) || bytes.Contains(res.body, []byte("Academics")) {
			t.Fatalf("a role leaked: %s", res.body)
		}
	}
	// The institution itself is still public, for the sign-in screen
	expect(t, e.do(t, http.MethodGet, fmt.Sprintf("/api/v1/institutions/%d", s.id), "", nil), http.StatusOK, "institution")
}

func TestSessionsFollowTheAccount(t *testing.T) {
	e := newEnv(t)
	s := e.newSchool(t)
	ctx := context.Background()

	// A token from before the account's tokens were revoked is refused
	stale := s.token(t, "teacher")
	if _, err := e.owner.Exec(ctx, "UPDATE users SET token_version = token_version + 1 WHERE id = $1", s.accounts["teacher"]); err != nil {
		t.Fatalf("bump: %v", err)
	}
	expect(t, e.do(t, http.MethodGet, "/api/v1/auth/me", stale, nil), http.StatusUnauthorized, "revoked token")

	// So is a suspended account's
	if _, err := e.owner.Exec(ctx, "UPDATE users SET status = 'suspended' WHERE id = $1", s.accounts["staff"]); err != nil {
		t.Fatalf("suspend: %v", err)
	}
	expect(t, e.do(t, http.MethodGet, "/api/v1/auth/me", s.token(t, "staff"), nil), http.StatusUnauthorized, "suspended account")

	// And a token claiming a role the account does not have
	forged, err := auth.GenerateToken(auth.Claims{UserID: s.accounts["student"], InstitutionID: s.id, RoleSlug: "admin", TokenVersion: 1}, testSecret)
	if err != nil {
		t.Fatalf("token: %v", err)
	}
	expect(t, e.do(t, http.MethodGet, "/api/v1/auth/me", forged, nil), http.StatusUnauthorized, "role mismatch")

	res := e.do(t, http.MethodGet, "/api/v1/auth/me", s.token(t, "admin"), nil)
	expect(t, res, http.StatusOK, "valid token")
	var me auth.UserResponse
	res.decode(t, &me)
	if me.Institution == nil || me.Institution.ID != s.id {
		t.Fatalf("me.institution = %+v", me.Institution)
	}
}

func TestDashboardSummaryRoute(t *testing.T) {
	e := newEnv(t)
	s := e.newSchool(t)
	ctx := context.Background()

	expect(t, e.do(t, http.MethodGet, "/api/v1/dashboard/summary", "", nil), http.StatusUnauthorized, "no token")

	// Sessions are checked as on every route
	stale := s.token(t, "staff")
	if _, err := e.owner.Exec(ctx, "UPDATE users SET token_version = token_version + 1 WHERE id = $1", s.accounts["staff"]); err != nil {
		t.Fatalf("bump: %v", err)
	}
	expect(t, e.do(t, http.MethodGet, "/api/v1/dashboard/summary", stale, nil), http.StatusUnauthorized, "revoked token")

	res := e.do(t, http.MethodGet, "/api/v1/dashboard/summary?date=2026-11-16", s.token(t, "admin"), nil)
	expect(t, res, http.StatusOK, "admin")
	var sum struct {
		Role      string          `json:"role"`
		Supported bool            `json:"supported"`
		School    json.RawMessage `json:"school"`
	}
	res.decode(t, &sum)
	if sum.Role != "admin" || !sum.Supported || len(sum.School) == 0 {
		t.Errorf("admin summary = %s", res.body)
	}
	if cc := res.header.Get("Cache-Control"); cc != "private, no-store" {
		t.Errorf("Cache-Control = %q", cc)
	}
}

func TestStudentTokenIsRefusedOnStaffEndpoints(t *testing.T) {
	e := newEnv(t)
	s := e.newSchool(t)
	student := s.token(t, "student")
	for _, rt := range []struct{ method, path string }{
		{http.MethodGet, "/api/v1/students"},
		{http.MethodPost, "/api/v1/students/enroll"},
		{http.MethodGet, "/api/v1/staff"},
		{http.MethodPost, "/api/v1/staff"},
		{http.MethodPost, "/api/v1/courses"},
		{http.MethodPost, "/api/v1/academics/terms"},
		{http.MethodPost, "/api/v1/timetable/slots"},
		{http.MethodGet, "/api/v1/attendance/roster"},
		{http.MethodPost, "/api/v1/attendance/batch"},
		{http.MethodGet, "/api/v1/gradebook/assessments"},
		{http.MethodPost, "/api/v1/gradebook/assessments/marks"},
		{http.MethodGet, "/api/v1/gradebook/institutional-overview"},
	} {
		expect(t, e.do(t, rt.method, rt.path, student, nil), http.StatusForbidden, rt.method+" "+rt.path)
	}
}

func TestCoreModulesAreIsolatedUnderRLS(t *testing.T) {
	e := newEnv(t)
	a, b := e.newSchool(t), e.newSchool(t)
	ctx := context.Background()
	// B enrolls a student; A's staff cannot see or reach them
	var studentID int64
	if err := e.owner.QueryRow(ctx, `
		INSERT INTO students (institution_id, user_id, admission_number) VALUES ($1, $2, 'B-1') RETURNING id`,
		b.id, b.accounts["student"]).Scan(&studentID); err != nil {
		t.Fatalf("fixture student: %v", err)
	}
	res := e.do(t, http.MethodGet, "/api/v1/students", a.token(t, "admin"), nil)
	expect(t, res, http.StatusOK, "A lists students")
	var list struct {
		Total int64 `json:"total"`
	}
	res.decode(t, &list)
	if list.Total != 0 {
		t.Fatalf("A sees %d students", list.Total)
	}
	expect(t, e.do(t, http.MethodGet, fmt.Sprintf("/api/v1/students/%d", studentID), a.token(t, "admin"), nil), http.StatusNotFound, "A reads B's student")
	res = e.do(t, http.MethodGet, "/api/v1/students", b.token(t, "admin"), nil)
	expect(t, res, http.StatusOK, "B lists students")
	res.decode(t, &list)
	if list.Total != 1 {
		t.Fatalf("B sees %d students, want 1", list.Total)
	}
	// Reads that take no institution from the token, if one were ever written, find nothing
	expect(t, e.do(t, http.MethodGet, "/api/v1/academics/overview", a.token(t, "admin"), nil), http.StatusOK, "A overview")
}

func TestRegistration(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	tag := fmt.Sprintf("reg%d", time.Now().UnixNano())
	body := map[string]any{
		"name": "Registration Test " + tag, "shortName": "RegTest", "code": strings.ToUpper(tag[:12]),
		"type": "University", "city": "Testville", "campus": "Main", "domain": tag + ".test",
		"established": 2001, "adminName": "Ada Admin", "adminEmail": "ada@" + tag + ".test",
		"adminPassword": "correct horse battery",
	}
	t.Cleanup(func() {
		var id int32
		if err := e.owner.QueryRow(ctx, "SELECT id FROM institutions WHERE domain = $1", tag+".test").Scan(&id); err == nil {
			e.dropSchool(t, id)
		}
	})

	short := map[string]any{}
	for k, v := range body {
		short[k] = v
	}
	short["adminPassword"] = "short"
	expect(t, e.do(t, http.MethodPost, "/api/v1/institutions", "", short), http.StatusBadRequest, "weak password")

	res := e.do(t, http.MethodPost, "/api/v1/institutions", "", body)
	expect(t, res, http.StatusCreated, "register")
	var created struct {
		ID int32 `json:"id"`
	}
	res.decode(t, &created)

	// Roles, departments, a current term and grades all came with it
	var roles, departments, terms, grades int
	if err := e.owner.QueryRow(ctx, `SELECT
		(SELECT COUNT(*) FROM roles WHERE institution_id = $1),
		(SELECT COUNT(*) FROM departments WHERE institution_id = $1),
		(SELECT COUNT(*) FROM academic_terms WHERE institution_id = $1 AND is_current),
		(SELECT COUNT(*) FROM grades WHERE institution_id = $1)`, created.ID).Scan(&roles, &departments, &terms, &grades); err != nil {
		t.Fatalf("count: %v", err)
	}
	if roles != len(role.DefaultInitialRoles) || departments == 0 || terms != 1 || grades == 0 {
		t.Fatalf("roles=%d departments=%d terms=%d grades=%d", roles, departments, terms, grades)
	}

	// The administrator signs in at once, as an admin of the new institution
	res = e.do(t, http.MethodPost, "/api/v1/auth/login", "", map[string]any{"institution_id": created.ID, "email": "ADA@" + tag + ".test", "password": "correct horse battery"})
	expect(t, res, http.StatusOK, "admin login")
	var login auth.LoginResponse
	res.decode(t, &login)
	if login.User.Role != "admin" || login.User.InstitutionID != created.ID {
		t.Fatalf("login user = %+v", login.User)
	}
	expect(t, e.do(t, http.MethodGet, "/api/v1/institutional-roles", login.Token, nil), http.StatusOK, "admin uses token")

	// No demo account was made for it
	var demo int
	if err := e.owner.QueryRow(ctx, "SELECT COUNT(*) FROM users WHERE institution_id = $1 AND email <> $2", created.ID, "ada@"+tag+".test").Scan(&demo); err != nil || demo != 0 {
		t.Fatalf("extra accounts = %d, %v", demo, err)
	}

	// Taken codes or domains conflict
	expect(t, e.do(t, http.MethodPost, "/api/v1/institutions", "", body), http.StatusConflict, "duplicate")

	// Emails are unique per institution: a second institution registers with
	// the same administrator email, and each sign-in reaches its own account
	other := map[string]any{}
	for k, v := range body {
		other[k] = v
	}
	other["code"], other["domain"], other["adminPassword"] = "X"+strings.ToUpper(tag[3:12]), "x"+tag+".test", "another long passphrase"
	t.Cleanup(func() {
		var id int32
		if err := e.owner.QueryRow(ctx, "SELECT id FROM institutions WHERE domain = $1", "x"+tag+".test").Scan(&id); err == nil {
			e.dropSchool(t, id)
		}
	})
	res = e.do(t, http.MethodPost, "/api/v1/institutions", "", other)
	expect(t, res, http.StatusCreated, "second institution, same admin email")
	var second struct {
		ID int32 `json:"id"`
	}
	res.decode(t, &second)
	adminEmail := "ada@" + tag + ".test"
	for _, c := range []struct {
		institution int32
		password    string
	}{{created.ID, "correct horse battery"}, {second.ID, "another long passphrase"}} {
		res = e.do(t, http.MethodPost, "/api/v1/auth/login", "", map[string]any{"institution_id": c.institution, "email": adminEmail, "password": c.password})
		expect(t, res, http.StatusOK, fmt.Sprintf("admin login at %d", c.institution))
		res.decode(t, &login)
		if login.User.InstitutionID != c.institution {
			t.Fatalf("signed in to %d, want %d", login.User.InstitutionID, c.institution)
		}
	}
	res = e.do(t, http.MethodPost, "/api/v1/auth/login", "", map[string]any{"institution_id": second.ID, "email": adminEmail, "password": "correct horse battery"})
	expect(t, res, http.StatusUnauthorized, "first institution's password at the second")
}

func TestRegistrationCanBeDisabled(t *testing.T) {
	e := newEnv(t, func(c *config.Config) {
		c.AllowSelfRegistration = false
		c.PlatformAdminSecret = "platform-secret"
	})
	expect(t, e.do(t, http.MethodPost, "/api/v1/institutions", "", map[string]any{"name": "Nope"}), http.StatusForbidden, "disabled")

	req := httptest.NewRequest(http.MethodPost, "/api/v1/institutions", strings.NewReader(`{"name":""}`))
	req.Header.Set("X-Platform-Admin-Secret", "platform-secret")
	rec := httptest.NewRecorder()
	e.handler.ServeHTTP(rec, req)
	// Past the gate, so the body is validated
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("with secret: status = %d, want 400", rec.Code)
	}
}

func TestLoginBacksOffAfterRepeatedFailures(t *testing.T) {
	e := newEnv(t)
	s := e.newSchool(t)
	creds := map[string]any{"institution_id": s.id, "email": "admin@" + s.domain, "password": "wrong"}
	for i := 0; i < 5; i++ {
		expect(t, e.do(t, http.MethodPost, "/api/v1/auth/login", "", creds), http.StatusUnauthorized, "wrong password")
	}
	res := e.do(t, http.MethodPost, "/api/v1/auth/login", "", creds)
	expect(t, res, http.StatusTooManyRequests, "after five failures")
	if res.header.Get("Retry-After") == "" {
		t.Error("no Retry-After")
	}
}

// setPassword gives a fixture account a password, so it can sign in.
func (e *env) setPassword(t *testing.T, userID int64, password string) {
	t.Helper()
	hash, err := auth.HashPassword(password)
	if err != nil {
		t.Fatalf("hash: %v", err)
	}
	if _, err := e.owner.Exec(context.Background(), "UPDATE users SET password_hash = $1 WHERE id = $2", hash, userID); err != nil {
		t.Fatalf("set password: %v", err)
	}
}

// addAccount gives the school an account with the email and password.
func (e *env) addAccount(t *testing.T, s school, slug, email, password string) int64 {
	t.Helper()
	var id int64
	if err := e.owner.QueryRow(context.Background(), `
		INSERT INTO users (institution_id, role_id, email, full_name, role, status)
		VALUES ($1, $2, $3, $4, $5, 'active') RETURNING id`,
		s.id, s.roleIDs[slug], email, "Shared "+slug, slug).Scan(&id); err != nil {
		t.Fatalf("fixture %s: %v", email, err)
	}
	e.setPassword(t, id, password)
	return id
}

func login(t *testing.T, e *env, institutionID any, email, password string) response {
	t.Helper()
	body := map[string]any{"email": email, "password": password}
	if institutionID != nil {
		body["institution_id"] = institutionID
	}
	return e.do(t, http.MethodPost, "/api/v1/auth/login", "", body)
}

func TestLoginIsBoundToTheInstitution(t *testing.T) {
	e := newEnv(t)
	a, b := e.newSchool(t), e.newSchool(t)
	email := "admin@" + a.domain
	e.setPassword(t, a.accounts["admin"], "school-a-password")

	res := login(t, e, a.id, email, "school-a-password")
	expect(t, res, http.StatusOK, "own institution")
	var ok auth.LoginResponse
	res.decode(t, &ok)
	if ok.User.InstitutionID != a.id {
		t.Fatalf("signed in to %d, want %d", ok.User.InstitutionID, a.id)
	}

	// The right email and password at another institution, at one that does not
	// exist, a wrong password and an unknown email are all refused alike
	refusals := map[string]response{
		"other institution":   login(t, e, b.id, email, "school-a-password"),
		"unknown institution": login(t, e, int32(2_000_000_000), email, "school-a-password"),
		"wrong password":      login(t, e, a.id, email, "not-the-password"),
		"unknown email":       login(t, e, a.id, "nobody@"+a.domain, "school-a-password"),
	}
	for name, res := range refusals {
		expect(t, res, http.StatusUnauthorized, name)
		if body := strings.TrimSpace(string(res.body)); body != `{"error":"invalid email or password"}` {
			t.Errorf("%s: body %s", name, body)
		}
	}

	// The institution is required
	expect(t, login(t, e, nil, email, "school-a-password"), http.StatusBadRequest, "no institution")
	expect(t, login(t, e, 0, email, "school-a-password"), http.StatusBadRequest, "institution zero")
}

func TestOneEmailAtTwoInstitutions(t *testing.T) {
	e := newEnv(t)
	a, b := e.newSchool(t), e.newSchool(t)
	// A student moves from A to B, keeping their personal email
	email := fmt.Sprintf("transfer%d@gmail.test", time.Now().UnixNano())
	idA := e.addAccount(t, a, "student", email, "password-at-a")
	idB := e.addAccount(t, b, "student", strings.ToUpper(email[:1])+email[1:], "password-at-b")
	if idA == idB {
		t.Fatal("one account for two institutions")
	}

	for _, c := range []struct {
		school   school
		password string
		userID   int64
	}{{a, "password-at-a", idA}, {b, "password-at-b", idB}} {
		res := login(t, e, c.school.id, email, c.password)
		expect(t, res, http.StatusOK, fmt.Sprintf("sign in at %d", c.school.id))
		var got auth.LoginResponse
		res.decode(t, &got)
		claims, err := auth.ParseToken(got.Token, testSecret)
		if err != nil {
			t.Fatalf("token: %v", err)
		}
		if got.User.InstitutionID != c.school.id || claims.InstitutionID != c.school.id || claims.UserID != c.userID {
			t.Fatalf("at %d: user %+v, claims %+v", c.school.id, got.User, claims)
		}
		// The session is the institution's own account
		res = e.do(t, http.MethodGet, "/api/v1/auth/me", got.Token, nil)
		expect(t, res, http.StatusOK, "me")
		var me auth.UserResponse
		res.decode(t, &me)
		if me.InstitutionID != c.school.id || me.ID != strconv.FormatInt(c.userID, 10) {
			t.Fatalf("me at %d = %+v", c.school.id, me)
		}
	}

	// A's password does not open B's account
	expect(t, login(t, e, b.id, email, "password-at-a"), http.StatusUnauthorized, "A's password at B")

	// Failed attempts at B lock B's account out, never A's. With A's password
	// above, these make five failures at B.
	for i := 0; i < 4; i++ {
		expect(t, login(t, e, b.id, email, "wrong"), http.StatusUnauthorized, "wrong password at B")
	}
	expect(t, login(t, e, b.id, email, "password-at-b"), http.StatusTooManyRequests, "B after five failures")
	expect(t, login(t, e, a.id, email, "password-at-a"), http.StatusOK, "A while B backs off")
}

func TestEnrolmentReusesAnEmailFromAnotherInstitution(t *testing.T) {
	e := newEnv(t)
	a, b := e.newSchool(t), e.newSchool(t)
	email := fmt.Sprintf("moving%d@gmail.test", time.Now().UnixNano())
	e.addAccount(t, a, "student", email, "password-at-a")

	// B enrolls the student under the same email: a new account of B's own
	enroll := map[string]any{"full_name": "Moving Student", "admission_number": "MV-1", "email": email}
	expect(t, e.do(t, http.MethodPost, "/api/v1/students/enroll", b.token(t, "admin"), enroll), http.StatusCreated, "enrol at B")
	var accounts int
	if err := e.owner.QueryRow(context.Background(), "SELECT COUNT(DISTINCT institution_id) FROM users WHERE email = $1", email).Scan(&accounts); err != nil || accounts != 2 {
		t.Fatalf("accounts across institutions = %d, %v", accounts, err)
	}

	// Within B the email stays one person's: a staff member cannot take it
	staff := map[string]any{"full_name": "Taken", "email": strings.ToUpper(email), "role": "teacher", "employee_id": "EMP-MV-1", "designation": "Teacher"}
	expect(t, e.do(t, http.MethodPost, "/api/v1/staff", b.token(t, "admin"), staff), http.StatusConflict, "email of B's student for B's staff")
}

func TestInstitutionDirectory(t *testing.T) {
	e := newEnv(t)
	s := e.newSchool(t)

	// Searched, never listed whole
	expect(t, e.do(t, http.MethodGet, "/api/v1/institutions", "", nil), http.StatusBadRequest, "no search")
	expect(t, e.do(t, http.MethodGet, "/api/v1/institutions?q=%20%20", "", nil), http.StatusBadRequest, "blank search")

	res := e.do(t, http.MethodGet, "/api/v1/institutions?q=%20"+s.domain+"%20", "", nil)
	expect(t, res, http.StatusOK, "search")
	var found []struct {
		ID     int32  `json:"id"`
		Domain string `json:"domain"`
	}
	res.decode(t, &found)
	if len(found) != 1 || found[0].ID != s.id {
		t.Fatalf("search for %s = %+v", s.domain, found)
	}

	res = e.do(t, http.MethodGet, fmt.Sprintf("/api/v1/institutions/%d", s.id), "", nil)
	expect(t, res, http.StatusOK, "by id")
	var one struct {
		ID     int32  `json:"id"`
		Domain string `json:"domain"`
	}
	res.decode(t, &one)
	if one.ID != s.id || one.Domain != s.domain {
		t.Fatalf("by id = %+v", one)
	}
	expect(t, e.do(t, http.MethodGet, "/api/v1/institutions/2000000000", "", nil), http.StatusNotFound, "unknown id")
	for _, bad := range []string{"abc", "0", "-3", "99999999999"} {
		expect(t, e.do(t, http.MethodGet, "/api/v1/institutions/"+bad, "", nil), http.StatusBadRequest, "id "+bad)
	}
}

func TestDemoSeedingStaysOffNonDemoInstitutions(t *testing.T) {
	e := newEnv(t)
	s := e.newSchool(t)
	ctx := tenant.System(context.Background())
	svc := auth.NewService(e.owner, testSecret)
	// Even asked to, demo personas only go to the domains listed
	if err := svc.SeedUsers(ctx, []string{"northgate.invalid"}); err != nil {
		t.Fatalf("seed: %v", err)
	}
	var personas int
	if err := e.owner.QueryRow(ctx, "SELECT COUNT(*) FROM users WHERE email = $1", "e.vance@"+s.domain).Scan(&personas); err != nil || personas != 0 {
		t.Fatalf("persona accounts on a non-demo institution: %d, %v", personas, err)
	}

	// With demo seeding off, startup seeds the permission catalog alone
	a := newApp(config.Config{JWTSecret: testSecret}, e.owner, slog.New(slog.NewTextHandler(io.Discard, nil)))
	t.Cleanup(func() { _ = a.auditWriter.Close(context.Background()) })
	var before, after int
	_ = e.owner.QueryRow(ctx, "SELECT COUNT(*) FROM users").Scan(&before)
	a.seed(ctx)
	_ = e.owner.QueryRow(ctx, "SELECT COUNT(*) FROM users").Scan(&after)
	if after != before {
		t.Fatalf("seeding with demo data off created %d accounts", after-before)
	}
}

func TestHealthAndReadiness(t *testing.T) {
	e := newEnv(t)
	expect(t, e.do(t, http.MethodGet, "/health", "", nil), http.StatusOK, "health")
	res := e.do(t, http.MethodGet, "/ready", "", nil)
	expect(t, res, http.StatusOK, "ready")
	if res.header.Get("X-Content-Type-Options") != "nosniff" || res.header.Get("X-Frame-Options") != "DENY" {
		t.Errorf("security headers missing: %v", res.header)
	}
}
