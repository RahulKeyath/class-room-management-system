package homework

import (
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math"
	"mime"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/RahulKeyath/class-room-management-system/backend/internal/httpx"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/storage"
)

// maxBodyBytes bounds a JSON body: a learner's written response (50,000
// characters, up to four bytes each) with its attachments.
const maxBodyBytes = 256 << 10

// multipartOverhead is what a multipart body may hold besides its file:
// boundaries, part headers, and a field or two.
const multipartOverhead = 64 << 10

// tooLargeMessage is the 413's message for an upload over max bytes.
func tooLargeMessage(max int64) string {
	return "a file must be at most " + formatUploadLimit(max)
}

// formatUploadLimit words an upload limit exactly, or (in MiB) rounded
// down, so it never claims more than is allowed: 20 MiB, 1.5 MiB, 512 KiB,
// 4 KiB, 1000 bytes.
func formatUploadLimit(max int64) string {
	const kib, mib = 1 << 10, 1 << 20
	switch {
	case max >= mib && max%mib == 0:
		return fmt.Sprintf("%d MiB", max/mib)
	case max >= mib:
		return fmt.Sprintf("%.1f MiB", math.Floor(float64(max)*10/mib)/10)
	case max >= kib && max%kib == 0:
		return fmt.Sprintf("%d KiB", max/kib)
	default:
		return fmt.Sprintf("%d bytes", max)
	}
}

// Handler serves /api/v1/homework. The router admits accounts by
// permission; the service holds each to what its permissions reach.
type Handler struct {
	service *Service
	// transfer is how long an upload or download may take, past the
	// server's ordinary deadlines (0 leaves them)
	transfer time.Duration
}

// NewHandler creates the homework HTTP handler. Uploads and downloads may
// take up to transfer.
func NewHandler(service *Service, transfer time.Duration) *Handler {
	return &Handler{service: service, transfer: transfer}
}

// writeServiceError answers a service error with its status: 404, 403,
// 400, 409, 413 (too large), 415 (a type not accepted), 507 (quota), or
// 500 (logged, details withheld), storage failures included.
func writeServiceError(w http.ResponseWriter, r *http.Request, err error, msg string) {
	var tooBig *http.MaxBytesError
	switch {
	case errors.Is(err, ErrNotFound):
		httpx.WriteError(w, http.StatusNotFound, ErrNotFound.Error())
	case errors.Is(err, ErrForbidden):
		httpx.WriteError(w, http.StatusForbidden, err.Error())
	case errors.Is(err, ErrValidation), errors.Is(err, ErrInvalidTarget):
		httpx.WriteError(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, ErrInvalidState):
		httpx.WriteError(w, http.StatusConflict, err.Error())
	case errors.Is(err, ErrTooLarge), errors.Is(err, storage.ErrTooLarge), errors.As(err, &tooBig):
		httpx.WriteError(w, http.StatusRequestEntityTooLarge, ErrTooLarge.Error())
	case errors.Is(err, storage.ErrRejected):
		httpx.WriteError(w, http.StatusUnsupportedMediaType, err.Error())
	case errors.Is(err, storage.ErrEmpty):
		httpx.WriteError(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, ErrQuotaExceeded):
		httpx.WriteError(w, http.StatusInsufficientStorage, ErrQuotaExceeded.Error())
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

// queryBool reads an optional true/false parameter.
func queryBool(w http.ResponseWriter, r *http.Request, name string) (bool, bool) {
	switch strings.ToLower(r.URL.Query().Get(name)) {
	case "", "false", "0":
		return false, true
	case "true", "1":
		return true, true
	}
	httpx.WriteError(w, http.StatusBadRequest, fmt.Sprintf("%s must be true or false", name))
	return false, false
}

// queryTime reads an optional RFC 3339 time, or a YYYY-MM-DD day (UTC),
// which as an end runs to its last microsecond.
func queryTime(w http.ResponseWriter, r *http.Request, name string, end bool) (*time.Time, bool) {
	raw := r.URL.Query().Get(name)
	if raw == "" {
		return nil, true
	}
	if t, err := time.Parse(time.RFC3339Nano, raw); err == nil {
		t = t.UTC()
		return &t, true
	}
	day, err := time.Parse(time.DateOnly, raw)
	if err != nil {
		httpx.WriteError(w, http.StatusBadRequest, fmt.Sprintf("%s must be an RFC 3339 time or a YYYY-MM-DD date", name))
		return nil, false
	}
	if end {
		day = day.Add(24*time.Hour - time.Microsecond)
	}
	return &day, true
}

func assignmentID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	return httpx.PathID(w, r, "id", 64, "invalid assignment id")
}

func resourceID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	return httpx.PathID(w, r, "id", 64, "invalid resource id")
}

// extendDeadlines gives a file transfer longer than the server's ordinary
// read and write deadlines; a connection that cannot is left as it is.
func (h *Handler) extendDeadlines(w http.ResponseWriter, read bool) {
	if h.transfer <= 0 {
		return
	}
	// errors (http.ErrNotSupported, under a test recorder) leave the
	// ordinary deadlines, which are then what bounds the transfer
	rc := http.NewResponseController(w)
	deadline := time.Now().Add(h.transfer)
	if read {
		_ = rc.SetReadDeadline(deadline)
	}
	_ = rc.SetWriteDeadline(deadline)
}

// ── The account's own ──────────────────────────────────────────────

// Summary handles GET /homework/summary: the figures heading the page (the
// board's, or a learner's). Filter: ward_id.
func (h *Handler) Summary(w http.ResponseWriter, r *http.Request) {
	actor, ok := httpx.ActorFrom(w, r)
	if !ok {
		return
	}
	wardID, ok := httpx.QueryID(w, r, "ward_id")
	if !ok {
		return
	}
	out, err := h.service.Summary(r.Context(), actor, wardID)
	if err != nil {
		writeServiceError(w, r, err, "failed to summarise homework")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

// My handles GET /homework/my: a page of a learner's homework. Filters:
// ward_id, state (comma-separated), order (asc, desc), course_id, q,
// cursor, limit.
func (h *Handler) My(w http.ResponseWriter, r *http.Request) {
	actor, ok := httpx.ActorFrom(w, r)
	if !ok {
		return
	}
	limit, ok := queryLimit(w, r)
	if !ok {
		return
	}
	wardID, ok := httpx.QueryID(w, r, "ward_id")
	if !ok {
		return
	}
	course, ok := httpx.QueryID32(w, r, "course_id")
	if !ok {
		return
	}
	query := r.URL.Query()
	page, err := h.service.ListMyAssignments(r.Context(), actor, MyFilter{
		WardID: wardID, State: query.Get("state"), Order: query.Get("order"), CourseID: course,
		Search: query.Get("q"), Cursor: query.Get("cursor"), Limit: limit,
	})
	if err != nil {
		writeServiceError(w, r, err, "failed to list your homework")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, page)
}

// MyResources handles GET /homework/resources/my: a page of the resources
// shared with a learner. Filters: ward_id, course_id, resource_type, q,
// cursor, limit.
func (h *Handler) MyResources(w http.ResponseWriter, r *http.Request) {
	actor, ok := httpx.ActorFrom(w, r)
	if !ok {
		return
	}
	limit, ok := queryLimit(w, r)
	if !ok {
		return
	}
	wardID, ok := httpx.QueryID(w, r, "ward_id")
	if !ok {
		return
	}
	course, ok := httpx.QueryID32(w, r, "course_id")
	if !ok {
		return
	}
	query := r.URL.Query()
	page, err := h.service.ListMyResources(r.Context(), actor, ResourceFilter{
		WardID: wardID, CourseID: course, ResourceType: query.Get("resource_type"),
		Search: query.Get("q"), Cursor: query.Get("cursor"), Limit: limit,
	})
	if err != nil {
		writeServiceError(w, r, err, "failed to list your resources")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, page)
}

// Get handles GET /homework/{id}: one assignment. Filter: ward_id.
func (h *Handler) Get(w http.ResponseWriter, r *http.Request) {
	actor, ok := httpx.ActorFrom(w, r)
	if !ok {
		return
	}
	id, ok := assignmentID(w, r)
	if !ok {
		return
	}
	wardID, ok := httpx.QueryID(w, r, "ward_id")
	if !ok {
		return
	}
	out, err := h.service.GetAssignment(r.Context(), actor, id, wardID)
	if err != nil {
		writeServiceError(w, r, err, "failed to load the assignment")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

// GetResource handles GET /homework/resources/{id}. Filter: ward_id.
func (h *Handler) GetResource(w http.ResponseWriter, r *http.Request) {
	actor, ok := httpx.ActorFrom(w, r)
	if !ok {
		return
	}
	id, ok := resourceID(w, r)
	if !ok {
		return
	}
	wardID, ok := httpx.QueryID(w, r, "ward_id")
	if !ok {
		return
	}
	out, err := h.service.GetResource(r.Context(), actor, id, wardID)
	if err != nil {
		writeServiceError(w, r, err, "failed to load the resource")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

// Download handles GET /homework/files/{id}/download: a file, as an
// attachment the browser neither sniffs nor renders.
func (h *Handler) Download(w http.ResponseWriter, r *http.Request) {
	actor, ok := httpx.ActorFrom(w, r)
	if !ok {
		return
	}
	id, ok := httpx.PathID(w, r, "id", 64, "invalid file id")
	if !ok {
		return
	}
	file, err := h.service.OpenFile(r.Context(), actor, id)
	if err != nil {
		writeServiceError(w, r, err, "failed to open the file")
		return
	}
	defer file.Body.Close()
	h.extendDeadlines(w, false)
	if err := storage.ServeDownload(w, r, file.Body, file.Name, file.MimeType, file.Size); err != nil {
		// the status line is gone: all that is left is to record it
		slog.WarnContext(r.Context(), "failed to send a file", "file_id", id, "error", err)
	}
}

// Upload handles POST /homework/files: one file, as the multipart field
// "file", streamed to storage (never buffered whole). 201 with the pending
// upload, to attach by its id.
//
// A request carries a single file: parts before the first "file" part are
// read and discarded (bounded by the body limit), and the request ends as
// that part is stored, so nothing after it is read or buffered. Several
// files take as many requests.
func (h *Handler) Upload(w http.ResponseWriter, r *http.Request) {
	actor, ok := httpx.ActorFrom(w, r)
	if !ok {
		return
	}
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mediaType != "multipart/form-data" {
		httpx.WriteError(w, http.StatusUnsupportedMediaType, "upload a file as multipart/form-data")
		return
	}
	max := h.service.MaxUploadBytes()
	if r.ContentLength > max+multipartOverhead {
		httpx.WriteError(w, http.StatusRequestEntityTooLarge, tooLargeMessage(max))
		return
	}
	h.extendDeadlines(w, true)
	r.Body = http.MaxBytesReader(w, r.Body, max+multipartOverhead)
	reader, err := r.MultipartReader()
	if err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid multipart body")
		return
	}
	for {
		part, err := reader.NextPart()
		if errors.Is(err, io.EOF) {
			httpx.WriteError(w, http.StatusBadRequest, `the body has no "file" part`)
			return
		}
		if err != nil {
			var tooBig *http.MaxBytesError
			if errors.As(err, &tooBig) {
				httpx.WriteError(w, http.StatusRequestEntityTooLarge, tooLargeMessage(max))
				return
			}
			httpx.WriteError(w, http.StatusBadRequest, "invalid multipart body")
			return
		}
		if part.FormName() != "file" {
			// skip anything else, bounded by the body's limit
			_, _ = io.Copy(io.Discard, part)
			part.Close()
			continue
		}
		name := part.FileName()
		if name == "" {
			part.Close()
			httpx.WriteError(w, http.StatusBadRequest, `the "file" part has no file name`)
			return
		}
		out, err := h.service.Upload(r.Context(), actor, name, part)
		part.Close()
		if err != nil {
			if errors.Is(err, ErrTooLarge) {
				httpx.WriteError(w, http.StatusRequestEntityTooLarge, tooLargeMessage(max))
				return
			}
			writeServiceError(w, r, err, "failed to upload the file")
			return
		}
		httpx.WriteJSON(w, http.StatusCreated, out)
		return
	}
}

// SaveSubmission handles PUT /homework/{id}/submission: the account's own
// work, saved as a draft or handed in.
func (h *Handler) SaveSubmission(w http.ResponseWriter, r *http.Request) {
	actor, ok := httpx.ActorFrom(w, r)
	if !ok {
		return
	}
	id, ok := assignmentID(w, r)
	if !ok {
		return
	}
	var in SubmissionInput
	if !httpx.DecodeBody(w, r, maxBodyBytes, &in) {
		return
	}
	out, err := h.service.SaveSubmission(r.Context(), actor, id, in)
	if err != nil {
		writeServiceError(w, r, err, "failed to save your work")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

// ── The board ──────────────────────────────────────────────────────

// List handles GET /homework: a page of the board. Filters: status,
// course_id, section_id, mine, needs_grading, due_from, due_to (RFC 3339 or
// YYYY-MM-DD), q, cursor, limit.
func (h *Handler) List(w http.ResponseWriter, r *http.Request) {
	actor, ok := httpx.ActorFrom(w, r)
	if !ok {
		return
	}
	limit, ok := queryLimit(w, r)
	if !ok {
		return
	}
	course, ok := httpx.QueryID32(w, r, "course_id")
	if !ok {
		return
	}
	section, ok := httpx.QueryID(w, r, "section_id")
	if !ok {
		return
	}
	mine, ok := queryBool(w, r, "mine")
	if !ok {
		return
	}
	needsGrading, ok := queryBool(w, r, "needs_grading")
	if !ok {
		return
	}
	from, ok := queryTime(w, r, "due_from", false)
	if !ok {
		return
	}
	to, ok := queryTime(w, r, "due_to", true)
	if !ok {
		return
	}
	query := r.URL.Query()
	page, err := h.service.ListAssignments(r.Context(), actor, BoardFilter{
		Status: query.Get("status"), CourseID: course, SectionID: section, Mine: mine, NeedsGrading: needsGrading,
		DueFrom: from, DueTo: to, Search: query.Get("q"), Cursor: query.Get("cursor"), Limit: limit,
	})
	if err != nil {
		writeServiceError(w, r, err, "failed to list assignments")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, page)
}

// ListResources handles GET /homework/resources: a page of the library.
// Filters: status, course_id, resource_type, pinned, mine, q, cursor, limit.
func (h *Handler) ListResources(w http.ResponseWriter, r *http.Request) {
	actor, ok := httpx.ActorFrom(w, r)
	if !ok {
		return
	}
	limit, ok := queryLimit(w, r)
	if !ok {
		return
	}
	course, ok := httpx.QueryID32(w, r, "course_id")
	if !ok {
		return
	}
	pinned, ok := queryBool(w, r, "pinned")
	if !ok {
		return
	}
	mine, ok := queryBool(w, r, "mine")
	if !ok {
		return
	}
	query := r.URL.Query()
	page, err := h.service.ListResources(r.Context(), actor, ResourceFilter{
		Status: query.Get("status"), CourseID: course, ResourceType: query.Get("resource_type"),
		PinnedOnly: pinned, Mine: mine, Search: query.Get("q"), Cursor: query.Get("cursor"), Limit: limit,
	})
	if err != nil {
		writeServiceError(w, r, err, "failed to list resources")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, page)
}

// ── Setting homework ───────────────────────────────────────────────

// Options handles GET /homework/options: what the actor may set homework
// for. Filter: q (students matching it, two characters or more).
func (h *Handler) Options(w http.ResponseWriter, r *http.Request) {
	actor, ok := httpx.ActorFrom(w, r)
	if !ok {
		return
	}
	out, err := h.service.Options(r.Context(), actor, r.URL.Query().Get("q"))
	if err != nil {
		writeServiceError(w, r, err, "failed to load homework options")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

// Create handles POST /homework.
func (h *Handler) Create(w http.ResponseWriter, r *http.Request) {
	actor, ok := httpx.ActorFrom(w, r)
	if !ok {
		return
	}
	var in AssignmentInput
	if !httpx.DecodeBody(w, r, maxBodyBytes, &in) {
		return
	}
	out, err := h.service.CreateAssignment(r.Context(), actor, in)
	if err != nil {
		writeServiceError(w, r, err, "failed to create the assignment")
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, out)
}

// Update handles PUT /homework/{id}.
func (h *Handler) Update(w http.ResponseWriter, r *http.Request) {
	actor, ok := httpx.ActorFrom(w, r)
	if !ok {
		return
	}
	id, ok := assignmentID(w, r)
	if !ok {
		return
	}
	var in AssignmentInput
	if !httpx.DecodeBody(w, r, maxBodyBytes, &in) {
		return
	}
	out, err := h.service.UpdateAssignment(r.Context(), actor, id, in)
	if err != nil {
		writeServiceError(w, r, err, "failed to update the assignment")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

// SetStatus handles PATCH /homework/{id}/status.
func (h *Handler) SetStatus(w http.ResponseWriter, r *http.Request) {
	actor, ok := httpx.ActorFrom(w, r)
	if !ok {
		return
	}
	id, ok := assignmentID(w, r)
	if !ok {
		return
	}
	var in StatusInput
	if !httpx.DecodeBody(w, r, maxBodyBytes, &in) {
		return
	}
	out, err := h.service.SetAssignmentStatus(r.Context(), actor, id, in)
	if err != nil {
		writeServiceError(w, r, err, "failed to change the assignment's status")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

// Delete handles DELETE /homework/{id}.
func (h *Handler) Delete(w http.ResponseWriter, r *http.Request) {
	actor, ok := httpx.ActorFrom(w, r)
	if !ok {
		return
	}
	id, ok := assignmentID(w, r)
	if !ok {
		return
	}
	if err := h.service.DeleteAssignment(r.Context(), actor, id); err != nil {
		writeServiceError(w, r, err, "failed to delete the assignment")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// Submissions handles GET /homework/{id}/submissions: a page of the
// assignment's roster. Filters: state, q, cursor, limit.
func (h *Handler) Submissions(w http.ResponseWriter, r *http.Request) {
	actor, ok := httpx.ActorFrom(w, r)
	if !ok {
		return
	}
	id, ok := assignmentID(w, r)
	if !ok {
		return
	}
	limit, ok := queryLimit(w, r)
	if !ok {
		return
	}
	query := r.URL.Query()
	page, err := h.service.ListSubmissions(r.Context(), actor, id, RosterFilter{
		State: query.Get("state"), Search: query.Get("q"), Cursor: query.Get("cursor"), Limit: limit,
	})
	if err != nil {
		writeServiceError(w, r, err, "failed to list submissions")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, page)
}

func submissionID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	return httpx.PathID(w, r, "submission_id", 64, "invalid submission id")
}

// Submission handles GET /homework/{id}/submissions/{submission_id}.
func (h *Handler) Submission(w http.ResponseWriter, r *http.Request) {
	actor, ok := httpx.ActorFrom(w, r)
	if !ok {
		return
	}
	id, ok := assignmentID(w, r)
	if !ok {
		return
	}
	subID, ok := submissionID(w, r)
	if !ok {
		return
	}
	out, err := h.service.GetSubmission(r.Context(), actor, id, subID)
	if err != nil {
		writeServiceError(w, r, err, "failed to load the submission")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

// Grade handles POST /homework/{id}/submissions/{submission_id}/grade.
func (h *Handler) Grade(w http.ResponseWriter, r *http.Request) {
	actor, ok := httpx.ActorFrom(w, r)
	if !ok {
		return
	}
	id, ok := assignmentID(w, r)
	if !ok {
		return
	}
	subID, ok := submissionID(w, r)
	if !ok {
		return
	}
	var in GradeInput
	if !httpx.DecodeBody(w, r, maxBodyBytes, &in) {
		return
	}
	out, err := h.service.GradeSubmission(r.Context(), actor, id, subID, in)
	if err != nil {
		writeServiceError(w, r, err, "failed to grade the submission")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

// ── Sharing resources ──────────────────────────────────────────────

// CreateResource handles POST /homework/resources.
func (h *Handler) CreateResource(w http.ResponseWriter, r *http.Request) {
	actor, ok := httpx.ActorFrom(w, r)
	if !ok {
		return
	}
	var in ResourceInput
	if !httpx.DecodeBody(w, r, maxBodyBytes, &in) {
		return
	}
	out, err := h.service.CreateResource(r.Context(), actor, in)
	if err != nil {
		writeServiceError(w, r, err, "failed to share the resource")
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, out)
}

// UpdateResource handles PUT /homework/resources/{id}.
func (h *Handler) UpdateResource(w http.ResponseWriter, r *http.Request) {
	actor, ok := httpx.ActorFrom(w, r)
	if !ok {
		return
	}
	id, ok := resourceID(w, r)
	if !ok {
		return
	}
	var in ResourceInput
	if !httpx.DecodeBody(w, r, maxBodyBytes, &in) {
		return
	}
	out, err := h.service.UpdateResource(r.Context(), actor, id, in)
	if err != nil {
		writeServiceError(w, r, err, "failed to update the resource")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

// SetResourceStatus handles PATCH /homework/resources/{id}/status.
func (h *Handler) SetResourceStatus(w http.ResponseWriter, r *http.Request) {
	actor, ok := httpx.ActorFrom(w, r)
	if !ok {
		return
	}
	id, ok := resourceID(w, r)
	if !ok {
		return
	}
	var in ResourceStatusInput
	if !httpx.DecodeBody(w, r, maxBodyBytes, &in) {
		return
	}
	out, err := h.service.SetResourceStatus(r.Context(), actor, id, in)
	if err != nil {
		writeServiceError(w, r, err, "failed to change the resource's status")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

// DeleteResource handles DELETE /homework/resources/{id}.
func (h *Handler) DeleteResource(w http.ResponseWriter, r *http.Request) {
	actor, ok := httpx.ActorFrom(w, r)
	if !ok {
		return
	}
	id, ok := resourceID(w, r)
	if !ok {
		return
	}
	if err := h.service.DeleteResource(r.Context(), actor, id); err != nil {
		writeServiceError(w, r, err, "failed to delete the resource")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
