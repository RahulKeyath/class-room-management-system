package auth

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strings"

	"github.com/RahulKeyath/class-room-management-system/backend/internal/rbac"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/tenant"
)

type contextKey string

const (
	userIDKey        contextKey = "user_id"
	institutionIDKey contextKey = "institution_id"
	roleSlugKey      contextKey = "role_slug"
	roleIDKey        contextKey = "role_id"
	permissionsKey   contextKey = "permissions"
)

// ErrSessionRevoked is returned by a SessionValidator when a token no longer
// speaks for an active account with the role and institution it names.
var ErrSessionRevoked = errors.New("session is no longer valid")

// SessionValidator confirms that a token's account is still active, in the
// institution and role it names, and has not had its tokens revoked since,
// and says what that role grants.
type SessionValidator interface {
	ValidateSession(ctx context.Context, claims *Claims) error
	// RolePermissions is what the institution's role grants, failing with
	// ErrSessionRevoked when the role is missing or inactive.
	RolePermissions(ctx context.Context, institutionID, roleID int32) (rbac.Set, error)
}

// Option configures AuthMiddleware.
type Option func(*middlewareConfig)

type middlewareConfig struct {
	validator SessionValidator
	resolve   func(*Claims) rbac.Set
}

// WithSessionValidator checks every request's token against the account it
// names, so suspensions, role changes and revocations take effect at once,
// and authorizes it by what its role grants now. Production always uses it.
func WithSessionValidator(v SessionValidator) Option {
	return func(c *middlewareConfig) { c.validator = v }
}

// WithStaticPermissions grants every request the given permissions instead of
// its role's, for unit tests of handlers that have no database. Without either
// option a request is authenticated but granted nothing.
func WithStaticPermissions(perms ...rbac.Permission) Option {
	set := rbac.Of(perms...)
	return WithPermissionsFor(func(*Claims) rbac.Set { return set })
}

// WithPermissionsFor grants each request what resolve returns for its token
// instead of its role's, for unit tests of handlers that have no database
// (resolving, say, a default role's grants from the token's role key).
func WithPermissionsFor(resolve func(*Claims) rbac.Set) Option {
	return func(c *middlewareConfig) { c.resolve = resolve }
}

// AuthMiddleware rejects requests without a valid bearer token and attaches
// the authenticated identity to the request context, scoping the request's
// database access to the token's institution (see package tenant).
func AuthMiddleware(jwtSecret string, opts ...Option) func(http.Handler) http.Handler {
	var cfg middlewareConfig
	for _, opt := range opts {
		opt(&cfg)
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			scheme, token, found := strings.Cut(r.Header.Get("Authorization"), " ")
			if !found || !strings.EqualFold(scheme, "Bearer") {
				writeUnauthorized(w)
				return
			}

			claims, err := ParseToken(strings.TrimSpace(token), jwtSecret)
			if err != nil {
				writeUnauthorized(w)
				return
			}

			ctx := tenant.WithInstitution(r.Context(), claims.InstitutionID)
			var perms rbac.Set
			if cfg.resolve != nil {
				perms = cfg.resolve(claims)
			}
			if cfg.validator != nil {
				err := cfg.validator.ValidateSession(ctx, claims)
				if err == nil {
					perms, err = cfg.validator.RolePermissions(ctx, claims.InstitutionID, claims.RoleID)
				}
				if err != nil {
					if errors.Is(err, ErrSessionRevoked) {
						writeUnauthorized(w)
						return
					}
					slog.ErrorContext(ctx, "failed to validate session", "error", err, "user_id", claims.UserID)
					w.Header().Set("Content-Type", "application/json")
					w.WriteHeader(http.StatusServiceUnavailable)
					_, _ = w.Write([]byte(`{"error":"service temporarily unavailable"}`))
					return
				}
			}
			if perms == nil {
				perms = rbac.Set{}
			}

			ctx = context.WithValue(ctx, userIDKey, claims.UserID)
			ctx = context.WithValue(ctx, institutionIDKey, claims.InstitutionID)
			ctx = context.WithValue(ctx, roleSlugKey, claims.RoleSlug)
			ctx = context.WithValue(ctx, roleIDKey, claims.RoleID)
			ctx = context.WithValue(ctx, permissionsKey, perms)
			if slot, ok := ctx.Value(identitySlotKey{}).(*Identity); ok {
				*slot = Identity{UserID: claims.UserID, InstitutionID: claims.InstitutionID, Role: claims.RoleSlug}
			}
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

func writeUnauthorized(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusUnauthorized)
	_, _ = w.Write([]byte(`{"error":"unauthorized"}`))
}

// UserIDFromContext returns the authenticated user's ID.
func UserIDFromContext(ctx context.Context) (int64, bool) {
	id, ok := ctx.Value(userIDKey).(int64)
	return id, ok
}

// InstitutionIDFromContext returns the authenticated user's institution ID.
func InstitutionIDFromContext(ctx context.Context) (int32, bool) {
	id, ok := ctx.Value(institutionIDKey).(int32)
	return id, ok
}

// RoleSlugFromContext returns the authenticated user's role slug. It is for
// display and logging only; authorize with PermissionsFromContext.
func RoleSlugFromContext(ctx context.Context) (string, bool) {
	slug, ok := ctx.Value(roleSlugKey).(string)
	return slug, ok
}

// RoleIDFromContext returns the authenticated user's role.
func RoleIDFromContext(ctx context.Context) (int32, bool) {
	id, ok := ctx.Value(roleIDKey).(int32)
	return id, ok
}

// PermissionsFromContext returns what the authenticated user's role grants.
// It is false (and the set empty) outside AuthMiddleware.
func PermissionsFromContext(ctx context.Context) (rbac.Set, bool) {
	perms, ok := ctx.Value(permissionsKey).(rbac.Set)
	return perms, ok
}

// WithPermissions returns ctx carrying perms as the request's grants, for
// tests that call handlers or middleware without AuthMiddleware.
func WithPermissions(ctx context.Context, perms rbac.Set) context.Context {
	return context.WithValue(ctx, permissionsKey, perms)
}

// Identity is who a request was made by, once AuthMiddleware has run.
type Identity struct {
	UserID        int64
	InstitutionID int32
	Role          string
}

type identitySlotKey struct{}

// WithIdentitySlot gives middleware that runs before authentication (the
// request logger) a place where AuthMiddleware leaves the identity it finds.
func WithIdentitySlot(ctx context.Context) (context.Context, *Identity) {
	slot := &Identity{}
	return context.WithValue(ctx, identitySlotKey{}, slot), slot
}
