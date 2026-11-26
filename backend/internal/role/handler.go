package role

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/go-chi/chi/v5"

	"github.com/RahulKeyath/class-room-management-system/backend/internal/httpx"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/tenant"
)

const (
	maxBodyBytes          = 16 << 10
	maxRoleNameLen        = 100
	maxSlugLen            = 50
	maxDepartmentNameLen  = 50
	maxDescriptionLen     = 1000
	maxPermissionsPerRole = 100
	defaultColor          = "indigo"
	defaultIcon           = "ShieldCheck"
)

var (
	slugPattern    = regexp.MustCompile(`^[a-z0-9_]+$`)
	slugSeparators = regexp.MustCompile(`[^a-z0-9]+`)
	// A preset color name ("indigo") or a CSS hex color, which the role dialog sends ("#6366f1")
	colorPattern    = regexp.MustCompile(`^(?:[a-z]{1,30}|#(?:[0-9a-fA-F]{3}|[0-9a-fA-F]{6}))$`)
	iconNamePattern = regexp.MustCompile(`^[A-Za-z0-9]{1,50}$`)
	roleStatuses    = []string{"active", "inactive"}
)

// Handler exposes HTTP endpoints for the role domain.
type Handler struct {
	service *Service
}

// NewHandler creates a new role HTTP handler.
func NewHandler(service *Service) *Handler {
	return &Handler{service: service}
}

/* ── Departments ─────────────────────────────────────────── */

// ListDepartments handles GET /api/v1/departments
func (h *Handler) ListDepartments(w http.ResponseWriter, r *http.Request) {
	institutionID, ok := httpx.InstitutionIDFrom(w, r)
	if !ok {
		return
	}
	departments, err := h.service.ListDepartments(r.Context(), institutionID)
	if err != nil {
		writeServiceError(w, r, err, "failed to list departments")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, departments)
}

// CreateDepartment handles POST /api/v1/departments
func (h *Handler) CreateDepartment(w http.ResponseWriter, r *http.Request) {
	institutionID, ok := httpx.InstitutionIDFrom(w, r)
	if !ok {
		return
	}
	var req DepartmentRequest
	if !httpx.DecodeBody(w, r, maxBodyBytes, &req) {
		return
	}
	name, msg := normalizeDepartmentName(req.Name)
	if msg != "" {
		httpx.WriteError(w, http.StatusBadRequest, msg)
		return
	}
	created, err := h.service.CreateDepartment(r.Context(), institutionID, name)
	if err != nil {
		writeServiceError(w, r, err, "failed to create department")
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, created)
}

// RenameDepartment handles PUT /api/v1/departments/{name}
func (h *Handler) RenameDepartment(w http.ResponseWriter, r *http.Request) {
	institutionID, ok := httpx.InstitutionIDFrom(w, r)
	if !ok {
		return
	}
	oldName, ok := departmentParam(w, r)
	if !ok {
		return
	}
	var req DepartmentRequest
	if !httpx.DecodeBody(w, r, maxBodyBytes, &req) {
		return
	}
	newName, msg := normalizeDepartmentName(req.Name)
	if msg != "" {
		httpx.WriteError(w, http.StatusBadRequest, msg)
		return
	}
	renamed, err := h.service.RenameDepartment(r.Context(), institutionID, oldName, newName)
	if err != nil {
		writeServiceError(w, r, err, "failed to rename department")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, renamed)
}

// DeleteDepartment handles DELETE /api/v1/departments/{name}?reassign_to=
func (h *Handler) DeleteDepartment(w http.ResponseWriter, r *http.Request) {
	institutionID, ok := httpx.InstitutionIDFrom(w, r)
	if !ok {
		return
	}
	name, ok := departmentParam(w, r)
	if !ok {
		return
	}
	reassignTo := strings.TrimSpace(r.URL.Query().Get("reassign_to"))
	if reassignTo == name {
		httpx.WriteError(w, http.StatusBadRequest, "roles cannot be reassigned to the department being deleted")
		return
	}
	if err := h.service.DeleteDepartment(r.Context(), institutionID, name, reassignTo); err != nil {
		writeServiceError(w, r, err, "failed to delete department")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

/* ── Permissions ─────────────────────────────────────────── */

// ListPermissions handles GET /api/v1/permissions
func (h *Handler) ListPermissions(w http.ResponseWriter, r *http.Request) {
	permissions, err := h.service.ListPermissions(r.Context())
	if err != nil {
		writeServiceError(w, r, err, "failed to list permissions")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, permissions)
}

/* ── Roles ───────────────────────────────────────────────── */

// ListPublicRoles handles GET /api/v1/institutions/{id}/public-roles, the
// unauthenticated role picker of the sign-in screen: active roles only, and
// nothing of what they grant.
func (h *Handler) ListPublicRoles(w http.ResponseWriter, r *http.Request) {
	id, ok := httpx.PathID(w, r, "id", 32, "invalid institution id")
	if !ok {
		return
	}
	institutionID := int32(id)
	roles, err := h.service.ListPublicRoles(tenant.WithInstitution(r.Context(), institutionID), institutionID)
	if err != nil {
		writeServiceError(w, r, err, "failed to list roles")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, roles)
}

// ListRoles handles GET /api/v1/institutional-roles: every role of the
// signed-in institution, inactive ones included, with its permissions.
func (h *Handler) ListRoles(w http.ResponseWriter, r *http.Request) {
	institutionID, ok := httpx.InstitutionIDFrom(w, r)
	if !ok {
		return
	}
	roles, err := h.service.ListRoles(r.Context(), institutionID)
	if err != nil {
		writeServiceError(w, r, err, "failed to list roles")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, roles)
}

// CreateRole handles POST /api/v1/institutional-roles
func (h *Handler) CreateRole(w http.ResponseWriter, r *http.Request) {
	institutionID, ok := httpx.InstitutionIDFrom(w, r)
	if !ok {
		return
	}
	var req RoleRequest
	if !httpx.DecodeBody(w, r, maxBodyBytes, &req) {
		return
	}
	if msg := normalizeRole(&req, true); msg != "" {
		httpx.WriteError(w, http.StatusBadRequest, msg)
		return
	}
	created, err := h.service.CreateRole(r.Context(), institutionID, req)
	if err != nil {
		writeServiceError(w, r, err, "failed to create role")
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, created)
}

// UpdateRole handles PUT /api/v1/institutional-roles/{id}
func (h *Handler) UpdateRole(w http.ResponseWriter, r *http.Request) {
	institutionID, ok := httpx.InstitutionIDFrom(w, r)
	if !ok {
		return
	}
	id, ok := httpx.PathID(w, r, "id", 32, "invalid role id")
	if !ok {
		return
	}
	var req RoleRequest
	if !httpx.DecodeBody(w, r, maxBodyBytes, &req) {
		return
	}
	if msg := normalizeRole(&req, false); msg != "" {
		httpx.WriteError(w, http.StatusBadRequest, msg)
		return
	}
	updated, err := h.service.UpdateRole(r.Context(), institutionID, int32(id), req)
	if err != nil {
		writeServiceError(w, r, err, "failed to update role")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, updated)
}

// DeleteRole handles DELETE /api/v1/institutional-roles/{id}
func (h *Handler) DeleteRole(w http.ResponseWriter, r *http.Request) {
	institutionID, ok := httpx.InstitutionIDFrom(w, r)
	if !ok {
		return
	}
	id, ok := httpx.PathID(w, r, "id", 32, "invalid role id")
	if !ok {
		return
	}
	if err := h.service.DeleteRole(r.Context(), institutionID, int32(id)); err != nil {
		writeServiceError(w, r, err, "failed to delete role")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

/* ── Validation ──────────────────────────────────────────── */

// normalizeRole trims the request, applies defaults and returns the first
// problem found. A new role without a key takes one from its name; an update
// without one keeps the role's current key.
func normalizeRole(req *RoleRequest, isNew bool) string {
	req.Name = strings.TrimSpace(req.Name)
	req.Slug = strings.TrimSpace(req.Slug)
	req.Department = strings.TrimSpace(req.Department)
	req.Description = strings.TrimSpace(req.Description)
	req.Status = strings.ToLower(strings.TrimSpace(req.Status))
	// Lowercased so #6366F1 and #6366f1 are stored alike
	req.Color = strings.ToLower(strings.TrimSpace(req.Color))
	req.IconName = strings.TrimSpace(req.IconName)

	if req.Slug == "" && isNew {
		req.Slug = slugify(req.Name)
	}
	if req.Status == "" {
		req.Status = "active"
	}
	if req.Color == "" {
		req.Color = defaultColor
	}
	if req.IconName == "" {
		req.IconName = defaultIcon
	}

	seen := make(map[string]bool, len(req.Permissions))
	permissions := make([]string, 0, len(req.Permissions))
	for _, p := range req.Permissions {
		if p = strings.TrimSpace(p); p != "" && !seen[p] {
			seen[p] = true
			permissions = append(permissions, p)
		}
	}
	req.Permissions = permissions

	switch {
	case req.Name == "":
		return "role name is required"
	case utf8.RuneCountInString(req.Name) > maxRoleNameLen:
		return fmt.Sprintf("role name must be at most %d characters", maxRoleNameLen)
	case (isNew || req.Slug != "") && (len(req.Slug) > maxSlugLen || !slugPattern.MatchString(req.Slug)):
		return fmt.Sprintf("role key must be 1 to %d lowercase letters, digits or underscores", maxSlugLen)
	case utf8.RuneCountInString(req.Department) > maxDepartmentNameLen:
		return fmt.Sprintf("department must be at most %d characters", maxDepartmentNameLen)
	case utf8.RuneCountInString(req.Description) > maxDescriptionLen:
		return fmt.Sprintf("description must be at most %d characters", maxDescriptionLen)
	case !slices.Contains(roleStatuses, req.Status):
		return "status must be active or inactive"
	case !colorPattern.MatchString(req.Color):
		return "color is invalid"
	case !iconNamePattern.MatchString(req.IconName):
		return "icon name is invalid"
	case len(req.Permissions) > maxPermissionsPerRole:
		return fmt.Sprintf("a role may have at most %d permissions", maxPermissionsPerRole)
	}
	return ""
}

// slugify derives a role key from its name: "Exam Coordinator" → "exam_coordinator".
func slugify(name string) string {
	slug := strings.Trim(slugSeparators.ReplaceAllString(strings.ToLower(name), "_"), "_")
	if len(slug) > maxSlugLen {
		slug = strings.TrimRight(slug[:maxSlugLen], "_")
	}
	return slug
}

// normalizeDepartmentName trims a department name and returns the first problem with it.
func normalizeDepartmentName(raw string) (string, string) {
	name := strings.TrimSpace(raw)
	switch {
	case name == "":
		return "", "department name is required"
	case utf8.RuneCountInString(name) > maxDepartmentNameLen:
		return "", fmt.Sprintf("department name must be at most %d characters", maxDepartmentNameLen)
	case strings.ContainsFunc(name, unicode.IsControl):
		return "", "department name is invalid"
	}
	return name, ""
}

// departmentParam reads the {name} path parameter. chi hands it over still
// escaped when the path needed escaping beyond the default (a "/" in the
// name, say), so it is unescaped then.
func departmentParam(w http.ResponseWriter, r *http.Request) (string, bool) {
	raw := chi.URLParam(r, "name")
	if r.URL.RawPath != "" {
		unescaped, err := url.PathUnescape(raw)
		if err != nil {
			httpx.WriteError(w, http.StatusBadRequest, "invalid department name")
			return "", false
		}
		raw = unescaped
	}
	name := strings.TrimSpace(raw)
	if name == "" {
		httpx.WriteError(w, http.StatusBadRequest, "department name is required")
		return "", false
	}
	return name, true
}

// writeServiceError maps domain errors to responses; anything else stays internal.
func writeServiceError(w http.ResponseWriter, r *http.Request, err error, fallback string) {
	switch {
	case errors.Is(err, ErrNotFound):
		httpx.WriteError(w, http.StatusNotFound, err.Error())
	case errors.Is(err, ErrUnknownPermission):
		httpx.WriteError(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, ErrSlugTaken), errors.Is(err, ErrDepartmentTaken), errors.Is(err, ErrSystemRole),
		errors.Is(err, ErrRoleInUse):
		httpx.WriteError(w, http.StatusConflict, err.Error())
	default:
		httpx.ServerError(w, r, err, fallback)
	}
}
