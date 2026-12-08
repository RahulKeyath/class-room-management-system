package auth

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// maxLoginBodyBytes bounds the only request body accepted from unauthenticated callers.
const maxLoginBodyBytes = 4 << 10

// Handler exposes HTTP endpoints for the auth domain.
type Handler struct {
	service  *Service
	throttle *LoginThrottle
	audit    LoginAuditor
}

// LoginAttempt is one sign-in, as the audit trail records it. It never holds
// the password.
type LoginAttempt struct {
	InstitutionID int32
	// Email is the address signed in with, as normalized
	Email string
	// UserID is the account signed in to or, for a failure, the institution's
	// account the email named (0 for none)
	UserID   int64
	RoleID   int32
	RoleSlug string
	// Reason is why a failure failed (FailureReason)
	Reason string
	// RetryAfter is how long a throttled account must wait
	RetryAfter time.Duration
}

// LoginAuditor records sign-ins: those that succeed, fail or are throttled.
// It is called on the request's goroutine, so it must not block.
type LoginAuditor interface {
	LoginSucceeded(ctx context.Context, attempt LoginAttempt)
	LoginFailed(ctx context.Context, attempt LoginAttempt)
	LoginThrottled(ctx context.Context, attempt LoginAttempt)
}

// HandlerOption configures a Handler.
type HandlerOption func(*Handler)

// WithAuditWriter records every sign-in attempt to the audit trail.
func WithAuditWriter(a LoginAuditor) HandlerOption {
	return func(h *Handler) { h.audit = a }
}

// NewHandler creates a new auth HTTP handler.
func NewHandler(service *Service, opts ...HandlerOption) *Handler {
	h := &Handler{service: service, throttle: NewLoginThrottle()}
	for _, opt := range opts {
		opt(h)
	}
	return h
}

// Login handles POST /api/v1/auth/login. Every failure to authenticate gets
// the same 401, so the response never tells whether the email has an account
// at the institution, or at another one.
func (h *Handler) Login(w http.ResponseWriter, r *http.Request) {
	var req LoginRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxLoginBodyBytes)).Decode(&req); err != nil {
		writeJSONError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	email := strings.ToLower(strings.TrimSpace(req.Email))
	if req.InstitutionID <= 0 || email == "" || req.Password == "" {
		writeJSONError(w, http.StatusBadRequest, "institution_id, email, and password are required")
		return
	}

	key := throttleKey(req.InstitutionID, email)
	if wait := h.throttle.Wait(key); wait > 0 {
		if h.audit != nil {
			h.audit.LoginThrottled(r.Context(), LoginAttempt{InstitutionID: req.InstitutionID, Email: email, RetryAfter: wait})
		}
		w.Header().Set("Retry-After", strconv.Itoa(int(wait.Seconds())+1))
		writeJSONError(w, http.StatusTooManyRequests, "too many failed sign-in attempts; please try again later")
		return
	}

	resp, err := h.service.Login(r.Context(), req.InstitutionID, email, req.Password)
	if errors.Is(err, ErrInvalidCredentials) {
		h.throttle.Fail(key)
		if h.audit != nil {
			reason, userID := FailureReason(err)
			h.audit.LoginFailed(r.Context(), LoginAttempt{InstitutionID: req.InstitutionID, Email: email, UserID: userID, Reason: reason})
		}
		writeJSONError(w, http.StatusUnauthorized, "invalid email or password")
		return
	}
	if err != nil {
		slog.ErrorContext(r.Context(), "failed to log in", "error", err)
		writeJSONError(w, http.StatusInternalServerError, "failed to log in")
		return
	}
	h.throttle.Succeed(key)
	if h.audit != nil {
		userID, _ := strconv.ParseInt(resp.User.ID, 10, 64)
		h.audit.LoginSucceeded(r.Context(), LoginAttempt{
			InstitutionID: resp.User.InstitutionID,
			Email:         resp.User.Email,
			UserID:        userID,
			RoleID:        resp.User.RoleID,
			RoleSlug:      resp.User.Role,
		})
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(resp)
}

// throttleKey names the account failed sign-ins count against: the email at
// one institution. Failures at one institution never slow sign-ins to the same
// email's account at another.
func throttleKey(institutionID int32, email string) string {
	return strconv.FormatInt(int64(institutionID), 10) + ":" + email
}

// Me handles GET /api/v1/auth/me
func (h *Handler) Me(w http.ResponseWriter, r *http.Request) {
	userID, ok := UserIDFromContext(r.Context())
	if !ok {
		writeUnauthorized(w)
		return
	}

	user, err := h.service.GetProfile(r.Context(), userID)
	if errors.Is(err, ErrUserNotFound) {
		writeUnauthorized(w)
		return
	}
	if err != nil {
		slog.ErrorContext(r.Context(), "failed to load profile", "error", err)
		writeJSONError(w, http.StatusInternalServerError, "failed to load profile")
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(user)
}

func writeJSONError(w http.ResponseWriter, status int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(map[string]string{"error": msg})
}
