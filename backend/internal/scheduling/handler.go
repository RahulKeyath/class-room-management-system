package scheduling

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/RahulKeyath/class-room-management-system/backend/internal/httpx"
)

// maxBodyBytes bounds a request body: a full description and its selectors.
const maxBodyBytes = 64 << 10

// Handler serves one domain's routes: /api/v1/schedules (campus events and
// the venues) or /api/v1/exams (tests and exams). The router admits
// accounts by permission; the service holds each to what its permissions
// reach in the handler's domain.
type Handler struct {
	service *Service
	domain  Domain
}

// NewHandler creates the scheduling HTTP handler, serving campus events
// (/api/v1/schedules); ForDomain serves another domain with it.
func NewHandler(service *Service) *Handler {
	return &Handler{service: service, domain: DomainEvents}
}

// ForDomain is the handler serving the domain's routes: the same parsing,
// limits and error statuses, its reads and writes held to the domain.
func (h *Handler) ForDomain(d Domain) *Handler {
	return &Handler{service: h.service, domain: d}
}

// ConflictResponse is a 409 answering a double booking: what was run into.
type ConflictResponse struct {
	Error     string         `json:"error"`
	Conflicts []ConflictItem `json:"conflicts"`
}

// writeServiceError answers a service error with its status: 404, 403, 400
// or 409 for the sentinel errors (a double booking with its conflicts), 500
// (logged, details withheld) otherwise.
func writeServiceError(w http.ResponseWriter, r *http.Request, err error, msg string) {
	var conflict *ConflictError
	switch {
	case errors.As(err, &conflict):
		httpx.WriteJSON(w, http.StatusConflict, ConflictResponse{Error: conflict.Message, Conflicts: conflict.Conflicts})
	case errors.Is(err, ErrNotFound):
		httpx.WriteError(w, http.StatusNotFound, ErrNotFound.Error())
	case errors.Is(err, ErrForbiddenScope):
		httpx.WriteError(w, http.StatusForbidden, err.Error())
	case errors.Is(err, ErrInvalidTarget), errors.Is(err, ErrValidation):
		httpx.WriteError(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, ErrInvalidState), errors.Is(err, ErrVenueInactive),
		errors.Is(err, ErrVenueInUse), errors.Is(err, ErrDuplicateVenue):
		httpx.WriteError(w, http.StatusConflict, err.Error())
	default:
		httpx.ServerError(w, r, err, msg)
	}
}

func queryLimit(w http.ResponseWriter, r *http.Request) (int, bool) {
	raw := r.URL.Query().Get("limit")
	if raw == "" {
		return DefaultPageSize, true
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n < 1 || n > MaxPageSize {
		httpx.WriteError(w, http.StatusBadRequest, fmt.Sprintf("limit must be between 1 and %d", MaxPageSize))
		return 0, false
	}
	return n, true
}

// parseFilterTime is a list's from or to: an RFC 3339 time, or a YYYY-MM-DD
// day (UTC), which as an end (to) runs to its last microsecond. Empty is nil.
func parseFilterTime(name, raw string, end bool) (*time.Time, error) {
	if raw == "" {
		return nil, nil
	}
	if t, err := time.Parse(time.RFC3339Nano, raw); err == nil {
		t = t.UTC()
		return &t, nil
	}
	day, err := time.Parse(time.DateOnly, raw)
	if err != nil {
		return nil, invalid("%s must be an RFC 3339 time or a YYYY-MM-DD date", name)
	}
	if end {
		day = day.Add(24*time.Hour - time.Microsecond)
	}
	return &day, nil
}

// queryRange is the request's from and to, answering 400 for a malformed one.
func queryRange(w http.ResponseWriter, r *http.Request) (from, to *time.Time, ok bool) {
	query := r.URL.Query()
	from, err := parseFilterTime("from", query.Get("from"), false)
	if err == nil {
		to, err = parseFilterTime("to", query.Get("to"), true)
	}
	if err != nil {
		writeServiceError(w, r, err, "invalid date range")
		return nil, nil, false
	}
	return from, to, true
}

func eventID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	return httpx.PathID(w, r, "id", 64, "invalid booking id")
}

func venueID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	return httpx.PathID(w, r, "id", 64, "invalid venue id")
}

// ── The account's own schedule ─────────────────────────────────────

// MySchedule handles GET /{module}/my: a page of the account's own
// schedule. Filters: from, to (RFC 3339 or YYYY-MM-DD), event_type, status,
// ward_id (a guardian's ward), cursor, limit.
func (h *Handler) MySchedule(w http.ResponseWriter, r *http.Request) {
	actor, ok := httpx.ActorFrom(w, r)
	if !ok {
		return
	}
	limit, ok := queryLimit(w, r)
	if !ok {
		return
	}
	from, to, ok := queryRange(w, r)
	if !ok {
		return
	}
	wardID, ok := httpx.QueryID(w, r, "ward_id")
	if !ok {
		return
	}
	query := r.URL.Query()
	page, err := h.service.ListMy(r.Context(), actor, h.domain, MyScheduleFilter{
		EventType: query.Get("event_type"),
		Status:    query.Get("status"),
		WardID:    wardID,
		From:      from,
		To:        to,
		Cursor:    query.Get("cursor"),
		Limit:     limit,
	})
	if err != nil {
		writeServiceError(w, r, err, "failed to load your schedule")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, page)
}

// ── Venues ─────────────────────────────────────────────────────────

// ListVenues handles GET /{module}/venues?status=&venue_type=&q=.
func (h *Handler) ListVenues(w http.ResponseWriter, r *http.Request) {
	actor, ok := httpx.ActorFrom(w, r)
	if !ok {
		return
	}
	query := r.URL.Query()
	venues, err := h.service.ListVenues(r.Context(), actor, h.domain, VenueFilter{
		Status: query.Get("status"), VenueType: query.Get("venue_type"), Search: query.Get("q"),
	})
	if err != nil {
		writeServiceError(w, r, err, "failed to list venues")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"venues": venues})
}

// Availability handles GET /{module}/venues/availability?from=&to=: every
// active venue with its confirmed bookings in a window of at most 31 days.
func (h *Handler) Availability(w http.ResponseWriter, r *http.Request) {
	actor, ok := httpx.ActorFrom(w, r)
	if !ok {
		return
	}
	from, to, ok := queryRange(w, r)
	if !ok {
		return
	}
	if from == nil || to == nil {
		httpx.WriteError(w, http.StatusBadRequest, "from and to are required")
		return
	}
	resp, err := h.service.Availability(r.Context(), actor, h.domain, *from, *to)
	if err != nil {
		writeServiceError(w, r, err, "failed to load venue availability")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, resp)
}

// CreateVenue handles POST /schedules/venues.
func (h *Handler) CreateVenue(w http.ResponseWriter, r *http.Request) {
	actor, ok := httpx.ActorFrom(w, r)
	if !ok {
		return
	}
	var in VenueInput
	if !httpx.DecodeBody(w, r, maxBodyBytes, &in) {
		return
	}
	v, err := h.service.CreateVenue(r.Context(), actor, in)
	if err != nil {
		writeServiceError(w, r, err, "failed to create venue")
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, v)
}

// UpdateVenue handles PUT /schedules/venues/{id}.
func (h *Handler) UpdateVenue(w http.ResponseWriter, r *http.Request) {
	actor, ok := httpx.ActorFrom(w, r)
	if !ok {
		return
	}
	id, ok := venueID(w, r)
	if !ok {
		return
	}
	var in VenueInput
	if !httpx.DecodeBody(w, r, maxBodyBytes, &in) {
		return
	}
	v, err := h.service.UpdateVenue(r.Context(), actor, id, in)
	if err != nil {
		writeServiceError(w, r, err, "failed to update venue")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, v)
}

// SetVenueStatus handles PATCH /schedules/venues/{id}/status.
func (h *Handler) SetVenueStatus(w http.ResponseWriter, r *http.Request) {
	actor, ok := httpx.ActorFrom(w, r)
	if !ok {
		return
	}
	id, ok := venueID(w, r)
	if !ok {
		return
	}
	var in VenueStatusInput
	if !httpx.DecodeBody(w, r, 1<<10, &in) {
		return
	}
	v, err := h.service.SetVenueStatus(r.Context(), actor, id, in)
	if err != nil {
		writeServiceError(w, r, err, "failed to change venue status")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, v)
}

// ── The schedule board and bookings ────────────────────────────────

// List handles GET /{module}: the domain's board. Filters: event_type, status,
// venue_id, course_id, q, from, to (RFC 3339 or YYYY-MM-DD), cursor, limit.
func (h *Handler) List(w http.ResponseWriter, r *http.Request) {
	actor, ok := httpx.ActorFrom(w, r)
	if !ok {
		return
	}
	limit, ok := queryLimit(w, r)
	if !ok {
		return
	}
	from, to, ok := queryRange(w, r)
	if !ok {
		return
	}
	venue, ok := httpx.QueryID(w, r, "venue_id")
	if !ok {
		return
	}
	course, ok := httpx.QueryID32(w, r, "course_id")
	if !ok {
		return
	}
	query := r.URL.Query()
	page, err := h.service.List(r.Context(), actor, h.domain, ScheduleFilter{
		EventType: query.Get("event_type"),
		Status:    query.Get("status"),
		VenueID:   venue,
		CourseID:  course,
		Search:    query.Get("q"),
		From:      from,
		To:        to,
		Cursor:    query.Get("cursor"),
		Limit:     limit,
	})
	if err != nil {
		writeServiceError(w, r, err, "failed to list bookings")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, page)
}

// Get handles GET /{module}/{id}.
func (h *Handler) Get(w http.ResponseWriter, r *http.Request) {
	actor, ok := httpx.ActorFrom(w, r)
	if !ok {
		return
	}
	id, ok := eventID(w, r)
	if !ok {
		return
	}
	item, err := h.service.Get(r.Context(), actor, h.domain, id)
	if err != nil {
		writeServiceError(w, r, err, "failed to load booking")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, item)
}

// TargetOptions handles GET /{module}/target-options?q=&course_id=.
func (h *Handler) TargetOptions(w http.ResponseWriter, r *http.Request) {
	actor, ok := httpx.ActorFrom(w, r)
	if !ok {
		return
	}
	course, ok := httpx.QueryID32(w, r, "course_id")
	if !ok {
		return
	}
	resp, err := h.service.TargetOptions(r.Context(), actor, h.domain, r.URL.Query().Get("q"), course)
	if err != nil {
		writeServiceError(w, r, err, "failed to list scheduling options")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, resp)
}

// CheckConflicts handles POST /{module}/check-conflicts.
func (h *Handler) CheckConflicts(w http.ResponseWriter, r *http.Request) {
	actor, ok := httpx.ActorFrom(w, r)
	if !ok {
		return
	}
	var req ConflictCheckRequest
	if !httpx.DecodeBody(w, r, maxBodyBytes, &req) {
		return
	}
	report, err := h.service.CheckConflicts(r.Context(), actor, h.domain, req)
	if err != nil {
		writeServiceError(w, r, err, "failed to check conflicts")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, report)
}

// Create handles POST /{module}.
func (h *Handler) Create(w http.ResponseWriter, r *http.Request) {
	actor, ok := httpx.ActorFrom(w, r)
	if !ok {
		return
	}
	var in ScheduleInput
	if !httpx.DecodeBody(w, r, maxBodyBytes, &in) {
		return
	}
	item, err := h.service.Create(r.Context(), actor, h.domain, in)
	if err != nil {
		writeServiceError(w, r, err, "failed to create booking")
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, item)
}

// Update handles PUT /{module}/{id}.
func (h *Handler) Update(w http.ResponseWriter, r *http.Request) {
	actor, ok := httpx.ActorFrom(w, r)
	if !ok {
		return
	}
	id, ok := eventID(w, r)
	if !ok {
		return
	}
	var in ScheduleInput
	if !httpx.DecodeBody(w, r, maxBodyBytes, &in) {
		return
	}
	item, err := h.service.Update(r.Context(), actor, h.domain, id, in)
	if err != nil {
		writeServiceError(w, r, err, "failed to update booking")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, item)
}

// Cancel handles POST /{module}/{id}/cancel, with an optional
// {"reason": "...", "notify_recipients": true}.
func (h *Handler) Cancel(w http.ResponseWriter, r *http.Request) {
	actor, ok := httpx.ActorFrom(w, r)
	if !ok {
		return
	}
	id, ok := eventID(w, r)
	if !ok {
		return
	}
	var in CancelInput
	if r.ContentLength != 0 && !httpx.DecodeBody(w, r, 4<<10, &in) {
		return
	}
	item, err := h.service.Cancel(r.Context(), actor, h.domain, id, in)
	if err != nil {
		writeServiceError(w, r, err, "failed to cancel booking")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, item)
}

// SetStatus handles PATCH /{module}/{id}/status.
func (h *Handler) SetStatus(w http.ResponseWriter, r *http.Request) {
	actor, ok := httpx.ActorFrom(w, r)
	if !ok {
		return
	}
	id, ok := eventID(w, r)
	if !ok {
		return
	}
	var in StatusInput
	if !httpx.DecodeBody(w, r, 4<<10, &in) {
		return
	}
	item, err := h.service.SetStatus(r.Context(), actor, h.domain, id, in)
	if err != nil {
		writeServiceError(w, r, err, "failed to change booking status")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, item)
}

// Delete handles DELETE /{module}/{id}: the booking is removed for good
// (204), and the alert raised for it retracted.
func (h *Handler) Delete(w http.ResponseWriter, r *http.Request) {
	actor, ok := httpx.ActorFrom(w, r)
	if !ok {
		return
	}
	id, ok := eventID(w, r)
	if !ok {
		return
	}
	if err := h.service.Delete(r.Context(), actor, h.domain, id); err != nil {
		writeServiceError(w, r, err, "failed to delete booking")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ExamSummary handles GET /exams/summary?offset=&ward_id=: the exams page's
// figures, "today" being the viewer's day at its UTC offset in minutes (east
// of UTC, -840 to 840; 0 when absent).
func (h *Handler) ExamSummary(w http.ResponseWriter, r *http.Request) {
	actor, ok := httpx.ActorFrom(w, r)
	if !ok {
		return
	}
	var offset int
	if raw := r.URL.Query().Get("offset"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < -maxOffsetMinutes || n > maxOffsetMinutes {
			httpx.WriteError(w, http.StatusBadRequest,
				fmt.Sprintf("offset must be a whole number of minutes between %d and %d", -maxOffsetMinutes, maxOffsetMinutes))
			return
		}
		offset = n
	}
	wardID, ok := httpx.QueryID(w, r, "ward_id")
	if !ok {
		return
	}
	summary, err := h.service.ExamSummary(r.Context(), actor, SummaryFilter{OffsetMinutes: int32(offset), WardID: wardID})
	if err != nil {
		writeServiceError(w, r, err, "failed to load the exam summary")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, summary)
}
