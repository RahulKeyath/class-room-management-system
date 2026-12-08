package institution

import (
	"crypto/subtle"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/go-chi/chi/v5"

	"github.com/RahulKeyath/class-room-management-system/backend/internal/httpx"
)

const (
	maxBodyBytes         = 16 << 10
	maxSearchLen         = 100
	minAdminPasswordLen  = 12
	maxAdminPasswordLen  = 128
	maxAdminNameLen      = 100
	platformSecretHeader = "X-Platform-Admin-Secret"
)

var domainPattern = regexp.MustCompile(`^[a-z0-9-]+(\.[a-z0-9-]+)+$`)

var validTypes = map[string]bool{
	"K-12 Campus":          true,
	"University":           true,
	"Autonomous":           true,
	"International School": true,
}

// Options configure who may register institutions.
type Options struct {
	// AllowSelfRegistration lets anyone register an institution.
	AllowSelfRegistration bool
	// PlatformAdminSecret, when set, lets a caller presenting it in the
	// X-Platform-Admin-Secret header register even when self-registration is off.
	PlatformAdminSecret string
}

// Handler exposes HTTP endpoints for the institution domain.
type Handler struct {
	service *Service
	opts    Options
}

// NewHandler creates a new institution HTTP handler.
func NewHandler(service *Service, opts Options) *Handler {
	return &Handler{service: service, opts: opts}
}

// List handles GET /api/v1/institutions?q=, the public directory the sign-in
// screen searches. It is searched, never listed whole: a request without a
// search term is refused. Runs of whitespace in the search count as one space.
func (h *Handler) List(w http.ResponseWriter, r *http.Request) {
	search := strings.Join(strings.Fields(r.URL.Query().Get("q")), " ")
	if search == "" {
		httpx.WriteError(w, http.StatusBadRequest, "a search term (q) is required")
		return
	}
	if utf8.RuneCountInString(search) > maxSearchLen {
		httpx.WriteError(w, http.StatusBadRequest, fmt.Sprintf("search must be at most %d characters", maxSearchLen))
		return
	}
	institutions, err := h.service.List(r.Context(), search)
	if err != nil {
		httpx.ServerError(w, r, err, "failed to list institutions")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, institutions)
}

// GetByID handles GET /api/v1/institutions/{id}: one directory entry, so the
// sign-in screen can restore the institution last signed in to without
// loading the directory.
func (h *Handler) GetByID(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 32)
	if err != nil || id <= 0 {
		httpx.WriteError(w, http.StatusBadRequest, "invalid institution id")
		return
	}
	inst, err := h.service.GetByID(r.Context(), int32(id))
	switch {
	case errors.Is(err, ErrNotFound):
		httpx.WriteError(w, http.StatusNotFound, "institution not found")
	case err != nil:
		httpx.ServerError(w, r, err, "failed to fetch institution")
	default:
		httpx.WriteJSON(w, http.StatusOK, inst)
	}
}

// Register handles POST /api/v1/institutions: onboarding an institution with
// its first administrator. It is open to anyone when self-registration is
// allowed, and otherwise only to callers presenting the platform secret.
func (h *Handler) Register(w http.ResponseWriter, r *http.Request) {
	if !h.mayRegister(r) {
		httpx.WriteError(w, http.StatusForbidden, "self-service registration is disabled; contact the platform administrator")
		return
	}
	var req CreateInstitutionRequest
	if !httpx.DecodeBody(w, r, maxBodyBytes, &req) {
		return
	}
	if msg := normalizeAndValidate(&req, time.Now()); msg != "" {
		httpx.WriteError(w, http.StatusBadRequest, msg)
		return
	}

	created, err := h.service.Register(r.Context(), req)
	switch {
	case errors.Is(err, ErrDuplicate):
		httpx.WriteError(w, http.StatusConflict, "campus code or domain is already registered")
	case errors.Is(err, ErrAdminEmailTaken):
		httpx.WriteError(w, http.StatusConflict, "the administrator email already has an account; use another")
	case err != nil:
		httpx.ServerError(w, r, err, "failed to register institution")
	default:
		httpx.WriteJSON(w, http.StatusCreated, created)
	}
}

func (h *Handler) mayRegister(r *http.Request) bool {
	if h.opts.AllowSelfRegistration {
		return true
	}
	secret := r.Header.Get(platformSecretHeader)
	return h.opts.PlatformAdminSecret != "" && secret != "" &&
		subtle.ConstantTimeCompare([]byte(secret), []byte(h.opts.PlatformAdminSecret)) == 1
}

// normalizeAndValidate trims/canonicalizes the request and returns the first problem found.
func normalizeAndValidate(req *CreateInstitutionRequest, now time.Time) string {
	req.Name = strings.TrimSpace(req.Name)
	req.ShortName = strings.TrimSpace(req.ShortName)
	req.Code = strings.ToUpper(strings.TrimSpace(req.Code))
	req.City = strings.TrimSpace(req.City)
	req.Campus = strings.TrimSpace(req.Campus)
	req.Domain = strings.ToLower(strings.TrimSpace(req.Domain))
	req.Motto = strings.TrimSpace(req.Motto)
	req.Gradient = strings.TrimSpace(req.Gradient)
	req.AdminName = strings.TrimSpace(req.AdminName)
	req.AdminEmail = strings.ToLower(strings.TrimSpace(req.AdminEmail))

	switch {
	case req.Name == "" || utf8.RuneCountInString(req.Name) > 255:
		return "name is required (at most 255 characters)"
	case req.ShortName == "" || utf8.RuneCountInString(req.ShortName) > 100:
		return "shortName is required (at most 100 characters)"
	case req.Code == "" || len(req.Code) > 50:
		return "code is required (at most 50 characters)"
	case req.City == "" || req.Campus == "":
		return "city and campus are required"
	case utf8.RuneCountInString(req.City) > 100 || utf8.RuneCountInString(req.Campus) > 100:
		return "city and campus must be at most 100 characters"
	case !validTypes[req.Type]:
		return "type is invalid"
	case len(req.Domain) > 255 || !domainPattern.MatchString(req.Domain):
		return "domain is invalid"
	case req.Established < 1800 || int(req.Established) > now.Year():
		return "established year is out of range"
	case utf8.RuneCountInString(req.Motto) > 500:
		return "motto must be at most 500 characters"
	case len(req.Gradient) > 100:
		return "gradient is invalid"
	case req.AdminName == "" || utf8.RuneCountInString(req.AdminName) > maxAdminNameLen:
		return fmt.Sprintf("administrator name is required (at most %d characters)", maxAdminNameLen)
	case !httpx.ValidEmail(req.AdminEmail):
		return "administrator email is invalid"
	case utf8.RuneCountInString(req.AdminPassword) < minAdminPasswordLen:
		return fmt.Sprintf("administrator password must be at least %d characters", minAdminPasswordLen)
	case len(req.AdminPassword) > maxAdminPasswordLen:
		return fmt.Sprintf("administrator password must be at most %d bytes", maxAdminPasswordLen)
	case strings.TrimSpace(req.AdminPassword) == "":
		return "administrator password is invalid"
	}
	return ""
}
