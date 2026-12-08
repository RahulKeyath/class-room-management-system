package announcements

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/RahulKeyath/class-room-management-system/backend/internal/httpx"
)

// maxBodyBytes bounds a request body: a full-length body, in any script, and its selectors.
const maxBodyBytes = 64 << 10

// Handler serves /api/v1/notifications (an account's own feed) and
// /api/v1/announcements (the broadcast studio). The router admits accounts by
// permission; the service holds each to what its permissions reach.
type Handler struct {
	service *Service
}

// NewHandler creates the announcements HTTP handler.
func NewHandler(service *Service) *Handler {
	return &Handler{service: service}
}

// writeServiceError answers a service error with its status: 404, 403, 400
// or 409 for the sentinel errors, 500 (logged, details withheld) otherwise.
func writeServiceError(w http.ResponseWriter, r *http.Request, err error, msg string) {
	switch {
	case errors.Is(err, ErrNotFound):
		httpx.WriteError(w, http.StatusNotFound, ErrNotFound.Error())
	case errors.Is(err, ErrForbiddenScope):
		httpx.WriteError(w, http.StatusForbidden, err.Error())
	case errors.Is(err, ErrInvalidTarget), errors.Is(err, ErrValidation):
		httpx.WriteError(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, ErrArchived):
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

func announcementID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	return httpx.PathID(w, r, "id", 64, "invalid announcement id")
}

// ── /api/v1/notifications ──────────────────────────────────────────

// ListMyNotifications handles GET /notifications: a page of the account's
// feed, pinned first unless sort=recent. Filters: unread=true, kind ("alerts"
// for every automated kind), category, q, from and to (publish times, RFC
// 3339 or YYYY-MM-DD), cursor, limit.
func (h *Handler) ListMyNotifications(w http.ResponseWriter, r *http.Request) {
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
	query := r.URL.Query()
	f := NotificationFilter{
		Sort:       query.Get("sort"),
		UnreadOnly: query.Get("unread") == "true",
		Category:   query.Get("category"),
		Search:     query.Get("q"),
		From:       from,
		To:         to,
		Cursor:     query.Get("cursor"),
		Limit:      limit,
	}
	switch kind := query.Get("kind"); kind {
	case "":
	case "alerts":
		f.Kinds = AlertKinds
	default:
		f.Kinds = []string{kind}
	}
	page, err := h.service.ListNotifications(r.Context(), actor, f)
	if err != nil {
		writeServiceError(w, r, err, "failed to list notifications")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, page)
}

// UnreadCount handles GET /notifications/unread-count: the bell's figure.
func (h *Handler) UnreadCount(w http.ResponseWriter, r *http.Request) {
	actor, ok := httpx.ActorFrom(w, r)
	if !ok {
		return
	}
	resp, err := h.service.UnreadCount(r.Context(), actor)
	if err != nil {
		writeServiceError(w, r, err, "failed to count notifications")
		return
	}
	// Polled; never served from a cache
	w.Header().Set("Cache-Control", "no-store")
	httpx.WriteJSON(w, http.StatusOK, resp)
}

// MarkAllRead handles POST /notifications/read-all, with an optional
// {"up_to": "<an item's publish_at>"}.
func (h *Handler) MarkAllRead(w http.ResponseWriter, r *http.Request) {
	actor, ok := httpx.ActorFrom(w, r)
	if !ok {
		return
	}
	var req MarkReadAllRequest
	if r.ContentLength != 0 && !httpx.DecodeBody(w, r, 1<<10, &req) {
		return
	}
	resp, err := h.service.MarkAllRead(r.Context(), actor, req.UpTo)
	if err != nil {
		writeServiceError(w, r, err, "failed to mark notifications read")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, resp)
}

// MarkRead handles POST /notifications/{id}/read.
func (h *Handler) MarkRead(w http.ResponseWriter, r *http.Request) {
	h.setReadReceipt(w, r, h.service.MarkRead, "failed to mark notification read")
}

// MarkUnread handles POST /notifications/{id}/unread.
func (h *Handler) MarkUnread(w http.ResponseWriter, r *http.Request) {
	h.setReadReceipt(w, r, h.service.MarkUnread, "failed to mark notification unread")
}

// setReadReceipt answers a read-state change of one item: 204, or 404 for an
// item the account may not see.
func (h *Handler) setReadReceipt(w http.ResponseWriter, r *http.Request,
	write func(context.Context, Actor, int64) error, msg string) {
	actor, ok := httpx.ActorFrom(w, r)
	if !ok {
		return
	}
	id, ok := announcementID(w, r)
	if !ok {
		return
	}
	if err := write(r.Context(), actor, id); err != nil {
		writeServiceError(w, r, err, msg)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ── /api/v1/announcements ──────────────────────────────────────────

// ListBroadcasts handles GET /announcements: the studio's list. Filters:
// state (draft, scheduled, published, expired, archived), category,
// audience_type, q, from and to (publish times, RFC 3339 or YYYY-MM-DD),
// cursor, limit.
func (h *Handler) ListBroadcasts(w http.ResponseWriter, r *http.Request) {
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
	query := r.URL.Query()
	page, err := h.service.ListBroadcasts(r.Context(), actor, BroadcastFilter{
		State:        query.Get("state"),
		Category:     query.Get("category"),
		AudienceType: query.Get("audience_type"),
		Search:       query.Get("q"),
		From:         from,
		To:           to,
		Cursor:       query.Get("cursor"),
		Limit:        limit,
	})
	if err != nil {
		writeServiceError(w, r, err, "failed to list announcements")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, page)
}

// ListTargetOptions handles GET /announcements/targets?q=: what the account
// may address.
func (h *Handler) ListTargetOptions(w http.ResponseWriter, r *http.Request) {
	actor, ok := httpx.ActorFrom(w, r)
	if !ok {
		return
	}
	resp, err := h.service.TargetOptions(r.Context(), actor, r.URL.Query().Get("q"))
	if err != nil {
		writeServiceError(w, r, err, "failed to list announcement targets")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, resp)
}

// GetBroadcast handles GET /announcements/{id}.
func (h *Handler) GetBroadcast(w http.ResponseWriter, r *http.Request) {
	actor, ok := httpx.ActorFrom(w, r)
	if !ok {
		return
	}
	id, ok := announcementID(w, r)
	if !ok {
		return
	}
	item, err := h.service.GetBroadcast(r.Context(), actor, id)
	if err != nil {
		writeServiceError(w, r, err, "failed to load announcement")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, item)
}

// CreateBroadcast handles POST /announcements.
func (h *Handler) CreateBroadcast(w http.ResponseWriter, r *http.Request) {
	actor, ok := httpx.ActorFrom(w, r)
	if !ok {
		return
	}
	var req CreateAnnouncementRequest
	if !httpx.DecodeBody(w, r, maxBodyBytes, &req) {
		return
	}
	item, err := h.service.Create(r.Context(), actor, req)
	if err != nil {
		writeServiceError(w, r, err, "failed to create announcement")
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, item)
}

// UpdateBroadcast handles PUT /announcements/{id}.
func (h *Handler) UpdateBroadcast(w http.ResponseWriter, r *http.Request) {
	actor, ok := httpx.ActorFrom(w, r)
	if !ok {
		return
	}
	id, ok := announcementID(w, r)
	if !ok {
		return
	}
	var req UpdateAnnouncementRequest
	if !httpx.DecodeBody(w, r, maxBodyBytes, &req) {
		return
	}
	item, err := h.service.Update(r.Context(), actor, id, req)
	if err != nil {
		writeServiceError(w, r, err, "failed to update announcement")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, item)
}

// ArchiveBroadcast handles POST /announcements/{id}/archive.
func (h *Handler) ArchiveBroadcast(w http.ResponseWriter, r *http.Request) {
	actor, ok := httpx.ActorFrom(w, r)
	if !ok {
		return
	}
	id, ok := announcementID(w, r)
	if !ok {
		return
	}
	item, err := h.service.Archive(r.Context(), actor, id)
	if err != nil {
		writeServiceError(w, r, err, "failed to archive announcement")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, item)
}
