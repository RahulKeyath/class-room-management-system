package homework

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/RahulKeyath/class-room-management-system/backend/internal/audit"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/db"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/rbac"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/storage"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/tenant"
)

// canUpload reports whether the actor uploads files at all: to hand in its
// own work, or to attach to homework and resources.
func canUpload(a Actor) bool {
	return a.HasAny(rbac.HomeworkSubmit, rbac.HomeworkTeach, rbac.HomeworkManage)
}

// Upload keeps one file, pending until an assignment, submission or
// resource of the uploader's attaches it (PendingUploadTTL; later, it is
// purged). Its name is sanitized, its type decided by its content (see
// storage.Inspect), its size bounded, and the institution's storage quota
// enforced. Until attached, only its uploader may download it.
func (s *Service) Upload(ctx context.Context, actor Actor, filename string, src io.Reader) (*FileUpload, error) {
	if !canUpload(actor) {
		return nil, forbidden("uploading files needs the %s or %s permission", rbac.HomeworkSubmit, rbac.HomeworkTeach)
	}
	inst := actor.InstitutionID
	if s.limits.MaxInstitutionBytes > 0 {
		used, err := s.q.GetInstitutionLiveBytes(scoped(ctx, actor), inst)
		if err != nil {
			return nil, fmt.Errorf("failed to measure storage: %w", err)
		}
		if used >= s.limits.MaxInstitutionBytes {
			return nil, ErrQuotaExceeded
		}
	}
	up, err := storage.Inspect(filename, src)
	if err != nil {
		return nil, err
	}
	key, err := storage.NewKey(inst)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrStorage, err)
	}
	max := s.limits.MaxUploadBytes
	written, sum, err := s.store.Put(ctx, key, io.LimitReader(up.Body, max+1))
	if err != nil {
		var tooBig *http.MaxBytesError
		switch {
		case errors.As(err, &tooBig):
			return nil, ErrTooLarge
		case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
			return nil, err
		}
		return nil, fmt.Errorf("%w: %v", ErrStorage, err)
	}
	discard := func() {
		if err := s.store.Delete(context.WithoutCancel(ctx), key); err != nil {
			s.log.WarnContext(ctx, "failed to delete a refused upload", "error", err)
		}
	}
	if written > max {
		discard()
		return nil, ErrTooLarge
	}
	var out FileUpload
	var rel released
	now := stamp(s.now())
	err = tenant.WithTenantTx(ctx, s.pool, inst, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		// one upload of the institution at a time past this point, so two
		// cannot both fit under the quota together
		if err := q.LockInstitutionUploads(ctx, inst); err != nil {
			return fmt.Errorf("failed to lock uploads: %w", err)
		}
		expired, err := q.ListExpiredPendingFiles(ctx, db.ListExpiredPendingFilesParams{InstitutionID: inst, NowAt: pgTime(now), RowLimit: purgeBatch})
		if err != nil {
			return fmt.Errorf("failed to list expired uploads: %w", err)
		}
		if err := releaseFiles(ctx, q, inst, expired, &rel); err != nil {
			return err
		}
		if s.limits.MaxInstitutionBytes > 0 {
			used, err := q.GetInstitutionLiveBytes(ctx, inst)
			if err != nil {
				return fmt.Errorf("failed to measure storage: %w", err)
			}
			if used+written > s.limits.MaxInstitutionBytes {
				return ErrQuotaExceeded
			}
		}
		row, err := q.CreatePendingFileObject(ctx, db.CreatePendingFileObjectParams{
			InstitutionID: inst, UploadedByUserID: actor.UserID, StorageKey: key, OriginalName: up.Name,
			MimeType: up.MIME, ByteSize: written, Sha256Hex: sum, ExpiresAt: pgTime(now.Add(PendingUploadTTL)),
		})
		if err != nil {
			return fmt.Errorf("failed to record the upload: %w", err)
		}
		out = FileUpload{
			ID: row.ID, Name: row.OriginalName, MimeType: row.MimeType, ByteSize: row.ByteSize, SHA256: row.Sha256Hex,
			Status: row.Status, ExpiresAt: formatTime(row.ExpiresAt), CreatedAt: formatTime(row.CreatedAt),
		}
		return audit.LogTx(ctx, q, audit.Event{
			InstitutionID: inst,
			Category:      audit.CategoryHomework,
			Action:        "homework.file.uploaded",
			ResourceType:  "file_object",
			ResourceID:    audit.ID(row.ID),
			ResourceLabel: up.Name,
			Summary:       fmt.Sprintf("Uploaded %q (%s, %d bytes)", up.Name, up.MIME, written),
			Metadata:      map[string]any{"mime_type": up.MIME, "byte_size": written, "sha256": sum, "purged_expired": len(rel.ids)},
		})
	})
	if err != nil {
		discard()
		return nil, err
	}
	s.purge(ctx, rel)
	return &out, nil
}

// Download is a file a client may read: its bytes and how to name them.
type Download struct {
	Name     string
	MimeType string
	Size     int64
	Body     io.ReadCloser
}

// OpenFile opens a file for download, by what it is attached to:
//
//   - a pending upload: its uploader alone;
//   - an assignment's: whoever sees the assignment on the board, or as a
//     learner (or a learner's guardian) it is set for;
//   - a submission's: the learner, the learner's guardians, the
//     assignment's author, and homework.manage;
//   - a resource's: whoever sees it in the library, or as a learner (or a
//     guardian) it is shared with.
//
// Anything else (another institution's, a classmate's work, a draft) is
// not found: ids reveal nothing.
func (s *Service) OpenFile(ctx context.Context, actor Actor, id int64) (*Download, error) {
	if !hasHomework(actor) {
		return nil, forbidden("homework needs a homework permission")
	}
	ctx = scoped(ctx, actor)
	inst := actor.InstitutionID
	f, err := s.q.GetFileObjectDownloadContext(ctx, db.GetFileObjectDownloadContextParams{ID: id, InstitutionID: inst})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("failed to load the file: %w", err)
	}
	allowed, err := s.mayDownload(ctx, actor, f)
	if err != nil {
		return nil, err
	}
	if !allowed {
		return nil, ErrNotFound
	}
	body, err := s.store.Open(ctx, f.StorageKey)
	if errors.Is(err, storage.ErrNotFound) {
		s.log.WarnContext(ctx, "a file's bytes are missing", "file_id", f.ID)
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrStorage, err)
	}
	return &Download{Name: f.OriginalName, MimeType: f.MimeType, Size: f.ByteSize, Body: body}, nil
}

func (s *Service) mayDownload(ctx context.Context, actor Actor, f db.GetFileObjectDownloadContextRow) (bool, error) {
	inst := actor.InstitutionID
	switch {
	case f.Status == "pending":
		return f.UploadedByUserID.Valid && f.UploadedByUserID.Int64 == actor.UserID, nil
	case f.Status != "attached":
		return false, nil
	case f.OwnerKind == OwnerAssignment && f.AssignmentID > 0:
		author := pgtype.Int8{Int64: f.AssignmentAuthorID, Valid: f.AssignmentAuthorID > 0}
		if canBrowse(actor) {
			r, err := s.q.GetHomeworkAssignmentByID(ctx, db.GetHomeworkAssignmentByIDParams{ID: f.AssignmentID, InstitutionID: inst})
			if err != nil {
				return false, fmt.Errorf("failed to load the assignment: %w", err)
			}
			visible, err := boardVisible(ctx, s.q, actor, r)
			if err != nil || visible {
				return visible, err
			}
		} else if isAuthor(actor, author) {
			return true, nil
		}
		return s.learnersSeeAssignment(ctx, actor, f.AssignmentID)
	case f.OwnerKind == OwnerSubmission && f.SubmissionID > 0:
		if f.SubmissionStudentUserID == actor.UserID || canManage(actor) {
			return true, nil
		}
		if actor.Has(rbac.HomeworkTeach) && f.AssignmentAuthorID == actor.UserID {
			return true, nil
		}
		linked, err := s.q.IsGuardianOfStudent(ctx, db.IsGuardianOfStudentParams{UserID: actor.UserID, InstitutionID: inst, StudentID: f.SubmissionStudentID})
		if err != nil {
			return false, fmt.Errorf("failed to check guardianship: %w", err)
		}
		return linked && readsAsLearner(actor), nil
	case f.OwnerKind == OwnerResource && f.ResourceID > 0:
		author := pgtype.Int8{Int64: f.ResourceAuthorID, Valid: f.ResourceAuthorID > 0}
		if canBrowse(actor) && libraryVisible(actor, f.ResourceStatus, author) {
			return true, nil
		}
		if !readsAsLearner(actor) {
			return false, nil
		}
		learners, err := learnerIDs(ctx, s.q, actor)
		if err != nil {
			return false, err
		}
		return resourceVisibleTo(ctx, s.q, inst, f.ResourceID, learners)
	default:
		return false, nil
	}
}

// learnersSeeAssignment reports whether the assignment is set for the
// account itself or one of its wards.
func (s *Service) learnersSeeAssignment(ctx context.Context, actor Actor, assignmentID int64) (bool, error) {
	if !readsAsLearner(actor) {
		return false, nil
	}
	learners, err := learnerIDs(ctx, s.q, actor)
	if err != nil {
		return false, err
	}
	return assignmentVisibleTo(ctx, s.q, actor.InstitutionID, assignmentID, learners)
}
