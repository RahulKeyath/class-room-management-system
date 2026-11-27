package dashboard

import (
	"errors"
	"net/http"
	"time"

	"github.com/RahulKeyath/class-room-management-system/backend/internal/gradebook"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/httpx"
)

// nowFunc is the clock the day's classes and sessions are placed against;
// tests replace it.
var nowFunc = time.Now

// Handler exposes the dashboard summary over HTTP.
type Handler struct {
	service *Service
}

// NewHandler creates a new dashboard HTTP handler.
func NewHandler(service *Service) *Handler {
	return &Handler{service: service}
}

// Summary handles GET /api/v1/dashboard/summary?date=YYYY-MM-DD&student_id=
//
// date defaults to today in UTC; student_id is a parent's choice of child,
// ignored for everyone else.
func (h *Handler) Summary(w http.ResponseWriter, r *http.Request) {
	actor, ok := httpx.ActorFrom(w, r)
	if !ok {
		return
	}
	now := nowFunc()
	date, ok := httpx.QueryDate(w, r, now.UTC())
	if !ok {
		return
	}
	studentID, ok := httpx.QueryID(w, r, "student_id")
	if !ok {
		return
	}
	resp, err := h.service.Summary(r.Context(), Actor(actor), date, studentID, now)
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	// One account's figures, never to be shared by a cache
	w.Header().Set("Cache-Control", "private, no-store")
	httpx.WriteJSON(w, http.StatusOK, resp)
}

// writeServiceError answers as the gradebook does for the learner it could not
// resolve: 400 for a child who is not the parent's (so clients reset their
// choice), 404 for an account with no student or children.
func writeServiceError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, gradebook.ErrInvalidReference):
		httpx.WriteError(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, gradebook.ErrNoReportCard), errors.Is(err, gradebook.ErrStudentNotFound):
		httpx.WriteError(w, http.StatusNotFound, err.Error())
	default:
		httpx.ServerError(w, r, err, "failed to load the dashboard")
	}
}
