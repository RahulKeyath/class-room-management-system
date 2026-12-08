// Package httpx holds the HTTP plumbing shared by every domain package:
// identity and permission checks, request decoding, parameter parsing, JSON
// responses, validation helpers and the server's middleware.
package httpx

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/mail"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"

	"github.com/RahulKeyath/class-room-management-system/backend/internal/auth"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/rbac"
)

// Actor is the signed-in account a request is made by: who it is, from its
// token, and what its role grants, as of this request.
type Actor struct {
	InstitutionID int32
	UserID        int64
	RoleID        int32
	// Role is the role's key, for display and logs only. Never authorize by
	// it: an institution's roles are its own, renamed and created at will.
	Role        string
	Permissions rbac.Set
}

// Has reports whether the actor's role grants p.
func (a Actor) Has(p rbac.Permission) bool { return a.Permissions.Has(p) }

// HasAny reports whether the actor's role grants at least one of ps.
func (a Actor) HasAny(ps ...rbac.Permission) bool { return a.Permissions.HasAny(ps...) }

// HasAll reports whether the actor's role grants every one of ps.
func (a Actor) HasAll(ps ...rbac.Permission) bool { return a.Permissions.HasAll(ps...) }

// InstitutionIDFrom returns the signed-in institution, answering 401 when there is none.
func InstitutionIDFrom(w http.ResponseWriter, r *http.Request) (int32, bool) {
	id, ok := auth.InstitutionIDFromContext(r.Context())
	if !ok {
		WriteError(w, http.StatusUnauthorized, "unauthorized")
	}
	return id, ok
}

// ActorFrom returns the signed-in account, answering 401 when there is none.
func ActorFrom(w http.ResponseWriter, r *http.Request) (Actor, bool) {
	institutionID, ok := auth.InstitutionIDFromContext(r.Context())
	if !ok {
		WriteError(w, http.StatusUnauthorized, "unauthorized")
		return Actor{}, false
	}
	userID, ok := auth.UserIDFromContext(r.Context())
	if !ok {
		WriteError(w, http.StatusUnauthorized, "unauthorized")
		return Actor{}, false
	}
	role, _ := auth.RoleSlugFromContext(r.Context())
	roleID, _ := auth.RoleIDFromContext(r.Context())
	perms, _ := auth.PermissionsFromContext(r.Context())
	return Actor{InstitutionID: institutionID, UserID: userID, RoleID: roleID, Role: role, Permissions: perms}, true
}

// DecodeBody reads a JSON body of at most maxBytes into dest, answering 400
// (or 413 when it is too large) when it cannot.
func DecodeBody(w http.ResponseWriter, r *http.Request, maxBytes int64, dest any) bool {
	err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBytes)).Decode(dest)
	if err == nil {
		return true
	}
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		WriteError(w, http.StatusRequestEntityTooLarge, fmt.Sprintf("request body must be at most %d bytes", maxBytes))
		return false
	}
	WriteError(w, http.StatusBadRequest, "invalid request body")
	return false
}

// WriteJSON writes body as JSON with the given status.
func WriteJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(body); err != nil {
		// The status line is gone already; all that is left is to record it
		slog.Error("failed to encode response", "error", err)
	}
}

// WriteError writes {"error": msg} with the given status.
func WriteError(w http.ResponseWriter, status int, msg string) {
	WriteJSON(w, status, map[string]string{"error": msg})
}

// ServerError logs an unexpected failure with the request's id and answers 500
// with msg alone, so internal details never reach the client.
func ServerError(w http.ResponseWriter, r *http.Request, err error, msg string) {
	slog.ErrorContext(r.Context(), msg,
		"error", err,
		"request_id", middleware.GetReqID(r.Context()),
		"method", r.Method,
		"path", r.URL.Path,
	)
	WriteError(w, http.StatusInternalServerError, msg)
}

// PathID parses a positive URL parameter within the given bit size,
// answering 400 with invalidMsg when it is not one.
func PathID(w http.ResponseWriter, r *http.Request, param string, bitSize int, invalidMsg string) (int64, bool) {
	id, err := strconv.ParseInt(chi.URLParam(r, param), 10, bitSize)
	if err != nil || id <= 0 {
		WriteError(w, http.StatusBadRequest, invalidMsg)
		return 0, false
	}
	return id, true
}

// QueryID reads an optional positive id parameter.
func QueryID(w http.ResponseWriter, r *http.Request, param string) (*int64, bool) {
	raw := r.URL.Query().Get(param)
	if raw == "" {
		return nil, true
	}
	id, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || id <= 0 {
		WriteError(w, http.StatusBadRequest, fmt.Sprintf("invalid %s parameter", param))
		return nil, false
	}
	return &id, true
}

// QueryID32 reads an optional positive 32-bit id parameter.
func QueryID32(w http.ResponseWriter, r *http.Request, param string) (*int32, bool) {
	raw := r.URL.Query().Get(param)
	if raw == "" {
		return nil, true
	}
	id, err := strconv.ParseInt(raw, 10, 32)
	if err != nil || id <= 0 {
		WriteError(w, http.StatusBadRequest, fmt.Sprintf("invalid %s parameter", param))
		return nil, false
	}
	v := int32(id)
	return &v, true
}

// ValidEmail accepts a bare address of at most 255 bytes.
func ValidEmail(email string) bool {
	if email == "" || len(email) > 255 {
		return false
	}
	addr, err := mail.ParseAddress(email)
	return err == nil && addr.Address == email
}

// ValidPhone accepts common phone formatting with between 6 and 15 digits.
func ValidPhone(phone string) bool {
	if len(phone) > 50 {
		return false
	}
	digits := 0
	for i, c := range phone {
		switch {
		case c >= '0' && c <= '9':
			digits++
		case c == '+' && i == 0:
		case c == ' ' || c == '-' || c == '(' || c == ')' || c == '.':
		default:
			return false
		}
	}
	return digits >= 6 && digits <= 15
}

// LikeEscaper escapes a search term so LIKE matches it literally.
var LikeEscaper = strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)

// QueryDate reads the optional date parameter as a calendar day
// (YYYY-MM-DD), defaulting to the day it is now.
func QueryDate(w http.ResponseWriter, r *http.Request, now time.Time) (time.Time, bool) {
	raw := r.URL.Query().Get("date")
	if raw == "" {
		raw = now.Format(time.DateOnly)
	}
	date, err := time.Parse(time.DateOnly, raw)
	if err != nil {
		WriteError(w, http.StatusBadRequest, "date must be YYYY-MM-DD")
		return time.Time{}, false
	}
	return date, true
}
