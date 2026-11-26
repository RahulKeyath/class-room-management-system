package auth

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
)

// maxLoginBodyBytes bounds the only request body accepted from unauthenticated callers.
const maxLoginBodyBytes = 4 << 10

// Handler exposes HTTP endpoints for the auth domain.
type Handler struct {
	service  *Service
	throttle *LoginThrottle
}

// NewHandler creates a new auth HTTP handler.
func NewHandler(service *Service) *Handler {
	return &Handler{service: service, throttle: NewLoginThrottle()}
}

// Login handles POST /api/v1/auth/login
func (h *Handler) Login(w http.ResponseWriter, r *http.Request) {
	var req LoginRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxLoginBodyBytes)).Decode(&req); err != nil {
		writeJSONError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if req.Email == "" || req.Password == "" {
		writeJSONError(w, http.StatusBadRequest, "email and password are required")
		return
	}

	email := strings.ToLower(strings.TrimSpace(req.Email))
	if wait := h.throttle.Wait(email); wait > 0 {
		w.Header().Set("Retry-After", strconv.Itoa(int(wait.Seconds())+1))
		writeJSONError(w, http.StatusTooManyRequests, "too many failed sign-in attempts; please try again later")
		return
	}

	resp, err := h.service.Login(r.Context(), email, req.Password)
	if errors.Is(err, ErrInvalidCredentials) {
		h.throttle.Fail(email)
		writeJSONError(w, http.StatusUnauthorized, "invalid email or password")
		return
	}
	if err != nil {
		slog.ErrorContext(r.Context(), "failed to log in", "error", err)
		writeJSONError(w, http.StatusInternalServerError, "failed to log in")
		return
	}
	h.throttle.Succeed(email)

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(resp)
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
