package httpx

import (
	"net/http"
	"strings"

	"github.com/RahulKeyath/class-room-management-system/backend/internal/auth"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/rbac"
)

// PolicyMode is how a Policy combines its permissions.
type PolicyMode int

const (
	// AnyOf admits an account whose role grants at least one of the permissions.
	AnyOf PolicyMode = iota
	// AllOf admits an account whose role grants every one of them.
	AllOf
)

// Policy is a route's access rule: the permissions it needs, and how.
type Policy struct {
	Mode        PolicyMode
	Permissions []rbac.Permission
}

// Allows reports whether perms satisfy the policy. A policy naming no
// permission allows nobody.
func (p Policy) Allows(perms rbac.Set) bool {
	if len(p.Permissions) == 0 {
		return false
	}
	if p.Mode == AllOf {
		return perms.HasAll(p.Permissions...)
	}
	return perms.HasAny(p.Permissions...)
}

func (p Policy) String() string {
	ids := rbac.Strings(p.Permissions...)
	if p.Mode == AllOf {
		return "all of " + strings.Join(ids, ", ")
	}
	return "any of " + strings.Join(ids, ", ")
}

// PolicyAuditor is told of every request a policy refuses (the audit trail's
// rbac.access.denied). It is called on the request's goroutine, so it must
// not block.
type PolicyAuditor interface {
	AccessDenied(r *http.Request, policy Policy)
}

// PolicyHandler serves Next only to requests whose account's role satisfies
// Policy, answering 403 otherwise. It is exported so the router's tests can
// find the policy every route declares.
type PolicyHandler struct {
	Policy Policy
	Next   http.Handler
	// Auditor, when set, is told of every refusal
	Auditor PolicyAuditor
}

func (h *PolicyHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	perms, _ := auth.PermissionsFromContext(r.Context())
	if !h.Policy.Allows(perms) {
		if h.Auditor != nil {
			h.Auditor.AccessDenied(r, h.Policy)
		}
		WriteError(w, http.StatusForbidden, "you do not have access to this resource")
		return
	}
	h.Next.ServeHTTP(w, r)
}

func require(policy Policy, auditor PolicyAuditor) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return &PolicyHandler{Policy: policy, Next: next, Auditor: auditor}
	}
}

// Policies makes the same route restrictions as RequirePermission and its
// kin, reporting every refusal to an auditor.
type Policies struct {
	auditor PolicyAuditor
}

// WithPolicyAuditor returns route restrictions that report refusals to auditor.
func WithPolicyAuditor(auditor PolicyAuditor) Policies {
	return Policies{auditor: auditor}
}

// RequirePermission is RequirePermission, audited.
func (p Policies) RequirePermission(perm rbac.Permission) func(http.Handler) http.Handler {
	return require(Policy{Mode: AnyOf, Permissions: []rbac.Permission{perm}}, p.auditor)
}

// RequireAnyPermission is RequireAnyPermission, audited.
func (p Policies) RequireAnyPermission(perms ...rbac.Permission) func(http.Handler) http.Handler {
	return require(Policy{Mode: AnyOf, Permissions: perms}, p.auditor)
}

// RequireAllPermissions is RequireAllPermissions, audited.
func (p Policies) RequireAllPermissions(perms ...rbac.Permission) func(http.Handler) http.Handler {
	return require(Policy{Mode: AllOf, Permissions: perms}, p.auditor)
}

// RequirePermission restricts a route to accounts whose role grants perm. It
// must run after auth.AuthMiddleware, which attaches the grants.
func RequirePermission(perm rbac.Permission) func(http.Handler) http.Handler {
	return require(Policy{Mode: AnyOf, Permissions: []rbac.Permission{perm}}, nil)
}

// RequireAnyPermission restricts a route to accounts whose role grants at
// least one of perms.
func RequireAnyPermission(perms ...rbac.Permission) func(http.Handler) http.Handler {
	return require(Policy{Mode: AnyOf, Permissions: perms}, nil)
}

// RequireAllPermissions restricts a route to accounts whose role grants every
// one of perms.
func RequireAllPermissions(perms ...rbac.Permission) func(http.Handler) http.Handler {
	return require(Policy{Mode: AllOf, Permissions: perms}, nil)
}
