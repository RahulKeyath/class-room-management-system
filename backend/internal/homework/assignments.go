package homework

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/RahulKeyath/class-room-management-system/backend/internal/audit"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/db"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/rbac"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/storage"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/tenant"
)

// assignmentDraft is an assignment as it will be stored.
type assignmentDraft struct {
	title, instructions, kind, audience, mode, status string
	courseID                                          int32
	termID                                            *int32
	targets                                           []TargetRef
	dueAt                                             time.Time
	offset                                            int32
	allowLate                                         bool
	cutoff                                            *time.Time
	maxMarks                                          *float64
	attachments                                       []attachment
	notify                                            bool
}

// normalizeAssignment checks an assignment as written. status is what it is
// to become: draft or published.
func normalizeAssignment(in AssignmentInput, status string) (assignmentDraft, error) {
	var d assignmentDraft
	var err error
	if d.title, err = cleanLine("title", in.Title, MaxTitleLen, true); err != nil {
		return d, err
	}
	if d.instructions, err = cleanText("instructions", in.Instructions, MaxInstructionsLen, false); err != nil {
		return d, err
	}
	d.kind = strings.TrimSpace(in.AssignmentType)
	if d.kind == "" {
		d.kind = TypeHomework
	}
	if !slices.Contains(AssignmentTypes, d.kind) {
		return d, invalid("assignment_type must be one of %s", oneOf(AssignmentTypes))
	}
	if in.CourseID <= 0 {
		return d, invalid("course_id is required")
	}
	d.courseID = in.CourseID
	if in.AcademicTermID != nil && *in.AcademicTermID <= 0 {
		return d, invalid("academic_term_id must be positive")
	}
	d.termID = in.AcademicTermID
	d.audience = strings.TrimSpace(in.AudienceType)
	switch d.audience {
	case AudienceGrades, AudienceSections, AudienceIndividuals:
	case AudienceSchool:
		return d, invalid("homework is set for grades, sections or students, not the whole school")
	default:
		return d, invalid("audience_type must be one of grades, sections, individuals")
	}
	if d.targets, err = normalizeTargets(d.audience, in.Targets); err != nil {
		return d, err
	}
	if strings.TrimSpace(in.DueAt) == "" {
		return d, invalid("due_at is required")
	}
	if d.dueAt, d.offset, err = parseInstant("due_at", in.DueAt); err != nil {
		return d, err
	}
	d.allowLate = in.AllowLateSubmissions != nil && *in.AllowLateSubmissions
	if in.LateCutoffAt != nil && strings.TrimSpace(*in.LateCutoffAt) != "" {
		if !d.allowLate {
			return d, invalid("late_cutoff_at needs allow_late_submissions")
		}
		cutoff, _, err := parseInstant("late_cutoff_at", *in.LateCutoffAt)
		if err != nil {
			return d, err
		}
		if !cutoff.After(d.dueAt) {
			return d, invalid("late_cutoff_at must be after due_at")
		}
		d.cutoff = &cutoff
	}
	d.mode = strings.TrimSpace(in.SubmissionMode)
	if d.mode == "" {
		d.mode = ModeFileOrText
	}
	if !slices.Contains(SubmissionModes, d.mode) {
		return d, invalid("submission_mode must be one of %s", oneOf(SubmissionModes))
	}
	if in.MaxMarks != nil {
		if err := checkMarks("max_marks", *in.MaxMarks, MaxMarks, true); err != nil {
			return d, err
		}
		d.maxMarks = in.MaxMarks
	}
	if d.mode == ModeNone && (d.maxMarks != nil || d.allowLate) {
		return d, invalid("an assignment without submissions takes no marks or late submissions")
	}
	d.status = status
	if d.attachments, err = normalizeAttachments(in.Attachments); err != nil {
		return d, err
	}
	d.notify = in.NotifyRecipients == nil || *in.NotifyRecipients
	return d, nil
}

// CreateAssignment sets homework: as a draft (the default), or published to
// its learners, who are then told of it unless notify_recipients is false.
// Without homework.manage it is only for the sections and students the actor
// teaches.
func (s *Service) CreateAssignment(ctx context.Context, actor Actor, in AssignmentInput) (*AssignmentItem, error) {
	if !canTeach(actor) {
		return nil, forbidden("setting homework needs the %s permission", rbac.HomeworkTeach)
	}
	status := strings.TrimSpace(in.Status)
	if status == "" {
		status = StatusDraft
	}
	if status != StatusDraft && status != StatusPublished {
		return nil, invalid("a new assignment is a draft or published")
	}
	d, err := normalizeAssignment(in, status)
	if err != nil {
		return nil, err
	}
	now := stamp(s.now())
	if d.dueAt.Before(now) {
		return nil, invalid("due_at must not be in the past")
	}
	var id int64
	err = tenant.WithTenantTx(ctx, s.pool, actor.InstitutionID, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		inst := actor.InstitutionID
		courseName, err := validateCourse(ctx, q, inst, d.courseID, nil)
		if err != nil {
			return err
		}
		if d.termID, err = resolveTerm(ctx, q, inst, d.termID, d.dueAt.Add(time.Duration(d.offset)*time.Minute)); err != nil {
			return err
		}
		if err := validateTargets(ctx, q, actor, d.audience, d.targets, nil); err != nil {
			return err
		}
		pending, err := claimFiles(ctx, q, actor, OwnerAssignment, 0, fileIDsOf(d.attachments))
		if err != nil {
			return err
		}
		id, err = q.CreateHomeworkAssignment(ctx, db.CreateHomeworkAssignmentParams{
			InstitutionID: inst, AcademicTermID: pgOptInt4(d.termID), CourseID: d.courseID,
			Title: d.title, Instructions: d.instructions, AssignmentType: d.kind, AudienceType: d.audience,
			DueAt: pgTime(d.dueAt), UtcOffsetMinutes: d.offset, AllowLateSubmissions: d.allowLate,
			LateCutoffAt: pgOptTime(d.cutoff), SubmissionMode: d.mode, MaxMarks: pgOptFloat(d.maxMarks),
			Status: d.status, CreatedByUserID: actor.UserID,
		})
		if err != nil {
			return fmt.Errorf("failed to create the assignment: %w", err)
		}
		if err := writeAssignmentParts(ctx, q, inst, id, d); err != nil {
			return err
		}
		if err := attachFiles(ctx, q, inst, OwnerAssignment, id, pending); err != nil {
			return err
		}
		if d.status == StatusPublished && d.notify {
			if err := s.raiseAssignment(ctx, q, actor, id, d, courseName, false, false); err != nil {
				return err
			}
		}
		return audit.LogTx(ctx, q, audit.Event{
			InstitutionID: inst,
			Category:      audit.CategoryHomework,
			Action:        "homework.assignment.created",
			ResourceType:  "homework_assignment",
			ResourceID:    audit.ID(id),
			ResourceLabel: d.title,
			Summary:       fmt.Sprintf("Set %s %q for %s (%s), due %s", d.kind, d.title, courseName, d.status, d.dueAt.Format(time.RFC3339)),
			Metadata:      assignmentMetadata(d),
		})
	})
	if err != nil {
		return nil, err
	}
	return s.assignmentItem(ctx, actor, id)
}

func assignmentMetadata(d assignmentDraft) map[string]any {
	types, ids := targetTypesAndIDs(d.targets)
	return map[string]any{
		"assignment_type": d.kind, "course_id": d.courseID, "audience_type": d.audience,
		"target_types": types, "target_ids": ids, "due_at": d.dueAt.Format(time.RFC3339),
		"submission_mode": d.mode, "max_marks": d.maxMarks, "allow_late_submissions": d.allowLate,
		"status": d.status, "attachments": len(d.attachments), "notified": d.status == StatusPublished && d.notify,
	}
}

// writeAssignmentParts replaces an assignment's selectors and attachments.
func writeAssignmentParts(ctx context.Context, q *db.Queries, inst int32, id int64, d assignmentDraft) error {
	if err := q.DeleteAssignmentTargets(ctx, db.DeleteAssignmentTargetsParams{AssignmentID: id, InstitutionID: inst}); err != nil {
		return fmt.Errorf("failed to clear targets: %w", err)
	}
	types, ids := targetTypesAndIDs(d.targets)
	if err := q.InsertAssignmentTargetsBatch(ctx, db.InsertAssignmentTargetsBatchParams{
		AssignmentID: id, InstitutionID: inst, TargetTypes: types, TargetIds: ids,
	}); err != nil {
		return fmt.Errorf("failed to save targets: %w", err)
	}
	if err := q.DeleteAssignmentAttachments(ctx, db.DeleteAssignmentAttachmentsParams{AssignmentID: id, InstitutionID: inst}); err != nil {
		return fmt.Errorf("failed to clear attachments: %w", err)
	}
	if len(d.attachments) == 0 {
		return nil
	}
	fileIDs, kinds, labels, urls, orders := attachmentColumns(d.attachments)
	if err := q.InsertAssignmentAttachmentsBatch(ctx, db.InsertAssignmentAttachmentsBatchParams{
		AssignmentID: id, InstitutionID: inst, FileObjectIds: fileIDs, AttachmentTypes: kinds,
		Labels: labels, ExternalUrls: urls, SortOrders: orders,
	}); err != nil {
		return fmt.Errorf("failed to save attachments: %w", err)
	}
	return nil
}

// raiseAssignment tells an assignment's learners of it, through the hook;
// with syncOnly it only brings an alert raised before in line with it.
func (s *Service) raiseAssignment(ctx context.Context, q *db.Queries, actor Actor, id int64, d assignmentDraft, courseName string, dueChanged, syncOnly bool) error {
	if s.onAssignmentPublished == nil {
		return nil
	}
	return s.onAssignmentPublished(ctx, q, AssignmentNotice{
		InstitutionID: actor.InstitutionID, AssignmentID: id, AssignmentType: d.kind, Title: d.title,
		CourseName: courseName, DueAt: d.dueAt, UTCOffsetMinutes: d.offset, AudienceType: d.audience,
		Targets: d.targets, DueChanged: dueChanged, SyncOnly: syncOnly, By: actor.UserID,
	})
}

// assignmentFiles is the files an assignment's own attachments hold.
func assignmentFiles(ctx context.Context, q *db.Queries, inst int32, id int64) ([]int64, error) {
	rows, err := q.ListAssignmentAttachmentsByIDs(ctx, db.ListAssignmentAttachmentsByIDsParams{InstitutionID: inst, AssignmentIds: []int64{id}})
	if err != nil {
		return nil, fmt.Errorf("failed to load attachments: %w", err)
	}
	var ids []int64
	for _, r := range rows {
		if r.FileObjectID.Valid {
			ids = append(ids, r.FileObjectID.Int64)
		}
	}
	return ids, nil
}

// lockAssignment loads an assignment for change, refusing one the actor may
// not change: not found when it cannot see it either, forbidden otherwise.
func (s *Service) lockAssignment(ctx context.Context, q *db.Queries, actor Actor, id int64) (db.GetHomeworkAssignmentForUpdateRow, error) {
	a, err := q.GetHomeworkAssignmentForUpdate(ctx, db.GetHomeworkAssignmentForUpdateParams{ID: id, InstitutionID: actor.InstitutionID})
	if errors.Is(err, pgx.ErrNoRows) {
		return a, ErrNotFound
	}
	if err != nil {
		return a, fmt.Errorf("failed to load the assignment: %w", err)
	}
	if mayChange(actor, a.CreatedByUserID) {
		return a, nil
	}
	if a.Status == StatusDraft || !seesWholeBoard(actor) && !isAuthor(actor, a.CreatedByUserID) {
		return a, ErrNotFound
	}
	return a, forbidden("only the assignment's author or a homework manager can change it")
}

// UpdateAssignment replaces an assignment's details. A published one stays
// published (and its learners are told again when its due time moves, or
// with notify_recipients false its alert only takes the change quietly); a
// draft may be published by it, unless its due time has passed. Selectors kept from before stay even if the
// actor no longer teaches them; new ones are checked like a new assignment's.
func (s *Service) UpdateAssignment(ctx context.Context, actor Actor, id int64, in AssignmentInput) (*AssignmentItem, error) {
	if !canTeach(actor) {
		return nil, forbidden("setting homework needs the %s permission", rbac.HomeworkTeach)
	}
	var rel released
	err := tenant.WithTenantTx(ctx, s.pool, actor.InstitutionID, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		inst := actor.InstitutionID
		old, err := s.lockAssignment(ctx, q, actor, id)
		if err != nil {
			return err
		}
		status := strings.TrimSpace(in.Status)
		if status == "" {
			status = old.Status
		}
		switch {
		case status == old.Status && (status == StatusDraft || status == StatusPublished):
		case status == StatusPublished && old.Status == StatusDraft:
		case old.Status == StatusClosed || old.Status == StatusArchived:
			if status != old.Status {
				return invalid("change a %s assignment's status with the status endpoint", old.Status)
			}
		default:
			return invalid("an assignment is edited as a draft or published; use the status endpoint to close or archive it")
		}
		d, err := normalizeAssignment(in, status)
		if err != nil {
			return err
		}
		dueChanged := !old.DueAt.Time.Equal(d.dueAt)
		publishingDraft := old.Status == StatusDraft && d.status == StatusPublished
		if (dueChanged || publishingDraft) && d.dueAt.Before(stamp(s.now())) {
			if publishingDraft && !dueChanged {
				return invalid("its due date has passed: change it before publishing")
			}
			return invalid("due_at must not be in the past")
		}
		kept := old.CourseID
		courseName, err := validateCourse(ctx, q, inst, d.courseID, &kept)
		if err != nil {
			return err
		}
		if d.termID, err = resolveTerm(ctx, q, inst, d.termID, d.dueAt.Add(time.Duration(d.offset)*time.Minute)); err != nil {
			return err
		}
		oldTargets, err := q.ListAssignmentTargets(ctx, db.ListAssignmentTargetsParams{AssignmentID: id, InstitutionID: inst})
		if err != nil {
			return fmt.Errorf("failed to load targets: %w", err)
		}
		existing := map[string]bool{}
		for _, t := range oldTargets {
			existing[targetKey(TargetRef{Type: t.TargetType, ID: t.TargetID})] = true
		}
		if err := validateTargets(ctx, q, actor, d.audience, d.targets, existing); err != nil {
			return err
		}
		before, err := assignmentFiles(ctx, q, inst, id)
		if err != nil {
			return err
		}
		after := fileIDsOf(d.attachments)
		pending, err := claimFiles(ctx, q, actor, OwnerAssignment, id, after)
		if err != nil {
			return err
		}
		if err := q.UpdateHomeworkAssignment(ctx, db.UpdateHomeworkAssignmentParams{
			AcademicTermID: pgOptInt4(d.termID), CourseID: d.courseID, Title: d.title, Instructions: d.instructions,
			AssignmentType: d.kind, AudienceType: d.audience, DueAt: pgTime(d.dueAt), UtcOffsetMinutes: d.offset,
			AllowLateSubmissions: d.allowLate, LateCutoffAt: pgOptTime(d.cutoff), SubmissionMode: d.mode,
			MaxMarks: pgOptFloat(d.maxMarks), Status: d.status, ID: id, InstitutionID: inst,
		}); err != nil {
			return fmt.Errorf("failed to update the assignment: %w", err)
		}
		if err := writeAssignmentParts(ctx, q, inst, id, d); err != nil {
			return err
		}
		if err := attachFiles(ctx, q, inst, OwnerAssignment, id, pending); err != nil {
			return err
		}
		if err := releaseFiles(ctx, q, inst, dropped(before, after), &rel); err != nil {
			return err
		}
		if d.status == StatusPublished {
			switch {
			case d.notify:
				// a draft published now is news; a published one changed is
				// news again only when its due time moved
				if err := s.raiseAssignment(ctx, q, actor, id, d, courseName, old.Status == StatusPublished && dueChanged, false); err != nil {
					return err
				}
			case old.Status == StatusPublished:
				// told nothing anew, its alert (if it has one) still follows
				// its title, course, due time and audience
				if err := s.raiseAssignment(ctx, q, actor, id, d, courseName, dueChanged, true); err != nil {
					return err
				}
			}
		}
		changes := map[string]any{}
		if dueChanged {
			changes["due_at"] = map[string]any{"from": old.DueAt.Time.UTC().Format(time.RFC3339), "to": d.dueAt.Format(time.RFC3339)}
		}
		if old.Title != d.title {
			changes["title"] = map[string]any{"from": old.Title, "to": d.title}
		}
		if old.Status != d.status {
			changes["status"] = map[string]any{"from": old.Status, "to": d.status}
		}
		return audit.LogTx(ctx, q, audit.Event{
			InstitutionID: inst,
			Category:      audit.CategoryHomework,
			Action:        "homework.assignment.updated",
			ResourceType:  "homework_assignment",
			ResourceID:    audit.ID(id),
			ResourceLabel: d.title,
			Summary:       fmt.Sprintf("Updated %s %q (%s)", d.kind, d.title, d.status),
			Changes:       changes,
			Metadata:      assignmentMetadata(d),
		})
	})
	if err != nil {
		return nil, err
	}
	s.purge(ctx, rel)
	return s.assignmentItem(ctx, actor, id)
}

// statusMoves is the status changes an assignment allows.
var statusMoves = map[string][]string{
	StatusDraft:     {StatusPublished},
	StatusPublished: {StatusClosed, StatusArchived},
	StatusClosed:    {StatusPublished, StatusArchived},
	StatusArchived:  {StatusPublished, StatusClosed},
}

// SetAssignmentStatus publishes, closes, reopens or archives an assignment.
// Publishing tells its learners of it; archiving withdraws the alerts it and
// its feedback raised. A closed assignment stays readable but takes no work.
func (s *Service) SetAssignmentStatus(ctx context.Context, actor Actor, id int64, in StatusInput) (*AssignmentItem, error) {
	if !canTeach(actor) {
		return nil, forbidden("setting homework needs the %s permission", rbac.HomeworkTeach)
	}
	status := strings.TrimSpace(in.Status)
	if !slices.Contains(AssignmentStatuses, status) {
		return nil, invalid("status must be one of %s", oneOf(AssignmentStatuses))
	}
	err := tenant.WithTenantTx(ctx, s.pool, actor.InstitutionID, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		inst := actor.InstitutionID
		old, err := s.lockAssignment(ctx, q, actor, id)
		if err != nil {
			return err
		}
		if old.Status == status {
			return nil
		}
		if !slices.Contains(statusMoves[old.Status], status) {
			return badState("a %s assignment cannot be %s", old.Status, status)
		}
		if status == StatusPublished && old.Status == StatusDraft && old.DueAt.Time.Before(s.now()) {
			return invalid("its due date has passed: change it before publishing")
		}
		if err := q.SetHomeworkAssignmentStatus(ctx, db.SetHomeworkAssignmentStatusParams{Status: status, ID: id, InstitutionID: inst}); err != nil {
			return fmt.Errorf("failed to change the assignment's status: %w", err)
		}
		switch status {
		case StatusPublished:
			// reopening a closed one tells no one anew, but revives (and
			// brings up to date) the alert it raised, archived meanwhile or not
			if err := s.republishAssignment(ctx, q, actor, id, old.Status == StatusClosed); err != nil {
				return err
			}
		case StatusArchived:
			if err := s.withdrawAssignment(ctx, q, inst, id); err != nil {
				return err
			}
		}
		return audit.LogTx(ctx, q, audit.Event{
			InstitutionID: inst,
			Category:      audit.CategoryHomework,
			Action:        "homework.assignment.status_changed",
			ResourceType:  "homework_assignment",
			ResourceID:    audit.ID(id),
			ResourceLabel: old.Title,
			Summary:       fmt.Sprintf("Changed assignment %q from %s to %s", old.Title, old.Status, status),
			Changes:       map[string]any{"status": map[string]any{"from": old.Status, "to": status}},
		})
	})
	if err != nil {
		return nil, err
	}
	return s.assignmentItem(ctx, actor, id)
}

// republishAssignment raises a stored assignment's alert again: as news, or
// with syncOnly only the alert raised before (revived if archived), none
// where none was raised.
func (s *Service) republishAssignment(ctx context.Context, q *db.Queries, actor Actor, id int64, syncOnly bool) error {
	if s.onAssignmentPublished == nil {
		return nil
	}
	a, err := q.GetHomeworkAssignmentByID(ctx, db.GetHomeworkAssignmentByIDParams{ID: id, InstitutionID: actor.InstitutionID})
	if err != nil {
		return fmt.Errorf("failed to reload the assignment: %w", err)
	}
	targets, err := q.ListAssignmentTargets(ctx, db.ListAssignmentTargetsParams{AssignmentID: id, InstitutionID: actor.InstitutionID})
	if err != nil {
		return fmt.Errorf("failed to load targets: %w", err)
	}
	d := assignmentDraft{
		title: a.Title, kind: a.AssignmentType, audience: a.AudienceType,
		dueAt: a.DueAt.Time.UTC(), offset: a.UtcOffsetMinutes,
	}
	for _, t := range targets {
		d.targets = append(d.targets, TargetRef{Type: t.TargetType, ID: t.TargetID})
	}
	return s.raiseAssignment(ctx, q, actor, id, d, a.CourseName, false, syncOnly)
}

// withdrawAssignment retracts an assignment's alerts and its submissions' feedback alerts.
func (s *Service) withdrawAssignment(ctx context.Context, q *db.Queries, inst int32, id int64) error {
	if s.onAssignmentWithdrawn == nil {
		return nil
	}
	subs, err := q.ListAssignmentSubmissionIDs(ctx, db.ListAssignmentSubmissionIDsParams{InstitutionID: inst, AssignmentID: id})
	if err != nil {
		return fmt.Errorf("failed to list submissions: %w", err)
	}
	return s.onAssignmentWithdrawn(ctx, q, inst, id, subs...)
}

// DeleteAssignment deletes an assignment nobody has handed work in to (one
// with work handed in is archived instead), with its files and drafts.
func (s *Service) DeleteAssignment(ctx context.Context, actor Actor, id int64) error {
	if !canTeach(actor) {
		return forbidden("setting homework needs the %s permission", rbac.HomeworkTeach)
	}
	var rel released
	err := tenant.WithTenantTx(ctx, s.pool, actor.InstitutionID, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		inst := actor.InstitutionID
		old, err := s.lockAssignment(ctx, q, actor, id)
		if err != nil {
			return err
		}
		handedIn, err := q.CountHandedInSubmissions(ctx, db.CountHandedInSubmissionsParams{InstitutionID: inst, AssignmentID: id})
		if err != nil {
			return fmt.Errorf("failed to count submissions: %w", err)
		}
		if handedIn > 0 {
			return badState("work has been handed in to this assignment: archive it instead")
		}
		if err := s.withdrawAssignment(ctx, q, inst, id); err != nil {
			return err
		}
		files, err := q.ListAssignmentOwnedFileIDs(ctx, db.ListAssignmentOwnedFileIDsParams{InstitutionID: inst, AssignmentID: id})
		if err != nil {
			return fmt.Errorf("failed to list the assignment's files: %w", err)
		}
		if err := releaseFiles(ctx, q, inst, files, &rel); err != nil {
			return err
		}
		n, err := q.DeleteHomeworkAssignment(ctx, db.DeleteHomeworkAssignmentParams{ID: id, InstitutionID: inst})
		if err != nil {
			return fmt.Errorf("failed to delete the assignment: %w", err)
		}
		if n == 0 {
			return ErrNotFound
		}
		return audit.LogTx(ctx, q, audit.Event{
			InstitutionID: inst,
			Category:      audit.CategoryHomework,
			Action:        "homework.assignment.deleted",
			Severity:      audit.SeverityWarning,
			ResourceType:  "homework_assignment",
			ResourceID:    audit.ID(id),
			ResourceLabel: old.Title,
			Summary:       fmt.Sprintf("Deleted %s assignment %q", old.Status, old.Title),
			Metadata:      map[string]any{"status": old.Status, "files": len(files)},
		})
	})
	if err != nil {
		return err
	}
	s.purge(ctx, rel)
	return nil
}

// ── Reading ────────────────────────────────────────────────────────

// assignmentRow is the columns every assignment read shares.
type assignmentRow = db.GetHomeworkAssignmentByIDRow

func toAssignmentItem(actor Actor, r assignmentRow) AssignmentItem {
	change := mayChange(actor, r.CreatedByUserID)
	return AssignmentItem{
		ID: r.ID, Title: r.Title, Instructions: r.Instructions, AssignmentType: r.AssignmentType,
		AudienceType: r.AudienceType, CourseID: r.CourseID, CourseName: r.CourseName, CourseCode: r.CourseCode,
		AcademicTermID: optInt4(r.AcademicTermID), DueAt: formatTime(r.DueAt), UTCOffsetMinutes: r.UtcOffsetMinutes,
		AllowLateSubmissions: r.AllowLateSubmissions, LateCutoffAt: formatOptTime(r.LateCutoffAt),
		SubmissionMode: r.SubmissionMode, MaxMarks: optNumeric(r.MaxMarks), Status: r.Status,
		PublishedAt: formatOptTime(r.PublishedAt), CreatedByUserID: optInt8(r.CreatedByUserID),
		CreatedByName: r.CreatedByName, CreatedAt: formatTime(r.CreatedAt), UpdatedAt: formatTime(r.UpdatedAt),
		Targets: []TargetRef{}, Attachments: []AttachmentItem{},
		CanEdit: change, CanGrade: change && r.SubmissionMode != ModeNone, CanDelete: change,
	}
}

// decorateAssignments fills in items' attachments, and (for the board) their
// selectors and the work handed in, three queries for the page.
func decorateAssignments(ctx context.Context, q *db.Queries, inst int32, items []AssignmentItem, board bool) error {
	if len(items) == 0 {
		return nil
	}
	ids := make([]int64, len(items))
	at := make(map[int64]int, len(items))
	for i, it := range items {
		ids[i] = it.ID
		at[it.ID] = i
	}
	atts, err := q.ListAssignmentAttachmentsByIDs(ctx, db.ListAssignmentAttachmentsByIDsParams{InstitutionID: inst, AssignmentIds: ids})
	if err != nil {
		return fmt.Errorf("failed to load attachments: %w", err)
	}
	for _, r := range atts {
		it := &items[at[r.AssignmentID]]
		it.Attachments = append(it.Attachments, attachmentItem(r.ID, r.AttachmentType, r.Label, r.ExternalUrl, r.FileObjectID, r.FileName, r.MimeType, r.ByteSize))
	}
	if !board {
		return nil
	}
	labels, err := q.ListAssignmentTargetLabelsByIDs(ctx, db.ListAssignmentTargetLabelsByIDsParams{InstitutionID: inst, AssignmentIds: ids})
	if err != nil {
		return fmt.Errorf("failed to load targets: %w", err)
	}
	for _, r := range labels {
		it := &items[at[r.AssignmentID]]
		it.Targets = append(it.Targets, TargetRef{Type: r.TargetType, ID: r.TargetID, Label: r.Label})
	}
	counts, err := q.ListAssignmentSubmissionCountsByIDs(ctx, db.ListAssignmentSubmissionCountsByIDsParams{InstitutionID: inst, AssignmentIds: ids})
	if err != nil {
		return fmt.Errorf("failed to count submissions: %w", err)
	}
	for i := range items {
		items[i].Counts = &SubmissionCounts{}
	}
	for _, r := range counts {
		items[at[r.AssignmentID]].Counts = &SubmissionCounts{HandedIn: r.HandedIn, ToGrade: r.ToGrade, Late: r.Late, Returned: r.Returned, Graded: r.Graded}
	}
	return nil
}

// assignmentItem reads one assignment as its board shows it, after a change.
func (s *Service) assignmentItem(ctx context.Context, actor Actor, id int64) (*AssignmentItem, error) {
	ctx = scoped(ctx, actor)
	r, err := s.q.GetHomeworkAssignmentByID(ctx, db.GetHomeworkAssignmentByIDParams{ID: id, InstitutionID: actor.InstitutionID})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("failed to load the assignment: %w", err)
	}
	items := []AssignmentItem{toAssignmentItem(actor, r)}
	if err := decorateAssignments(ctx, s.q, actor.InstitutionID, items, true); err != nil {
		return nil, err
	}
	return &items[0], nil
}

// boardVisible reports whether the board shows the actor an assignment:
// homework.manage everything; homework.view everything but others' drafts;
// homework.teach alone its own, and the published work of the sections and
// students it teaches.
func boardVisible(ctx context.Context, q *db.Queries, actor Actor, r assignmentRow) (bool, error) {
	if canManage(actor) || isAuthor(actor, r.CreatedByUserID) {
		return true, nil
	}
	if r.Status == StatusDraft {
		return false, nil
	}
	if actor.Has(rbac.HomeworkView) {
		return true, nil
	}
	if !actor.Has(rbac.HomeworkTeach) {
		return false, nil
	}
	targets, err := q.ListAssignmentTargets(ctx, db.ListAssignmentTargetsParams{AssignmentID: r.ID, InstitutionID: actor.InstitutionID})
	if err != nil {
		return false, fmt.Errorf("failed to load targets: %w", err)
	}
	refs := make([]TargetRef, len(targets))
	for i, t := range targets {
		refs[i] = TargetRef{Type: t.TargetType, ID: t.TargetID}
	}
	return teachesAudience(ctx, q, actor, refs)
}

// ListAssignments is a page of the homework board, latest due first: with
// homework.view or manage the institution's, with homework.teach alone the
// actor's own.
func (s *Service) ListAssignments(ctx context.Context, actor Actor, f BoardFilter) (*AssignmentPage, error) {
	if !canBrowse(actor) {
		return nil, forbidden("the homework board needs the %s permission", rbac.HomeworkView)
	}
	if f.Status != "" && !slices.Contains(AssignmentStatuses, f.Status) {
		return nil, invalid("status must be one of %s", oneOf(AssignmentStatuses))
	}
	search, err := likePattern(f.Search)
	if err != nil {
		return nil, err
	}
	limit := clampLimit(f.Limit)
	p := db.ListAssignmentsCursorParams{
		InstitutionID: actor.InstitutionID, Status: f.Status, AllDrafts: canManage(actor), ActorUserID: actor.UserID,
		CourseID: pgOptInt4(f.CourseID), SectionID: pgOptInt8(f.SectionID), NeedsGrading: f.NeedsGrading,
		DueFrom: pgOptTime(f.DueFrom), DueTo: pgOptTime(f.DueTo), Search: search, PageLimit: int32(limit + 1),
	}
	if f.Mine || !seesWholeBoard(actor) {
		p.CreatedByUserID = pgtype.Int8{Int64: actor.UserID, Valid: true}
	}
	if f.Cursor != "" {
		c, err := decodeCursor(f.Cursor)
		if err != nil {
			return nil, err
		}
		t, err := c.time()
		if err != nil {
			return nil, err
		}
		p.HasCursor, p.AfterDueAt, p.AfterID = true, pgTime(t), c.ID
	}
	ctx = scoped(ctx, actor)
	rows, err := s.q.ListAssignmentsCursor(ctx, p)
	if err != nil {
		return nil, fmt.Errorf("failed to list assignments: %w", err)
	}
	page := &AssignmentPage{Items: []AssignmentItem{}}
	if len(rows) > limit {
		rows, page.HasMore = rows[:limit], true
	}
	for _, r := range rows {
		page.Items = append(page.Items, toAssignmentItem(actor, assignmentRow(r)))
	}
	if page.HasMore {
		last := rows[len(rows)-1]
		page.NextCursor = encodeCursor(pageCursor{At: formatTime(last.DueAt), ID: last.ID})
	}
	if err := decorateAssignments(ctx, s.q, actor.InstitutionID, page.Items, true); err != nil {
		return nil, err
	}
	return page, nil
}

// learnerStates is what a learner's feed may be filtered by.
var learnerStates = []string{StatePending, StateOverdue, StateSubmitted, StateReturned, StateGraded, StateInfo}

// parseStates reads a comma-separated state filter.
func parseStates(raw string) ([]string, error) {
	out := []string{}
	for _, part := range strings.Split(raw, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		if !slices.Contains(learnerStates, part) {
			return nil, invalid("state must be one of %s", oneOf(learnerStates))
		}
		if !slices.Contains(out, part) {
			out = append(out, part)
		}
	}
	return out, nil
}

// ListMyAssignments is a page of a learner's homework: the account's own, or
// a ward's (ward_id, else the first). Work still to do comes soonest due
// first; the rest latest first. An account without homework.self or
// homework.submit has none.
func (s *Service) ListMyAssignments(ctx context.Context, actor Actor, f MyFilter) (*MyAssignmentPage, error) {
	if !hasHomework(actor) {
		return nil, forbidden("homework needs a homework permission")
	}
	if !readsAsLearner(actor) {
		// an account that only browses or sets homework has none of its own
		return &MyAssignmentPage{Items: []AssignmentItem{}, Wards: []WardItem{}}, nil
	}
	states, err := parseStates(f.State)
	if err != nil {
		return nil, err
	}
	ascending := len(states) > 0
	for _, st := range states {
		if st != StatePending && st != StateOverdue && st != StateReturned {
			ascending = false
		}
	}
	switch f.Order {
	case "":
	case "asc":
		ascending = true
	case "desc":
		ascending = false
	default:
		return nil, invalid("order must be asc or desc")
	}
	search, err := likePattern(f.Search)
	if err != nil {
		return nil, err
	}
	limit := clampLimit(f.Limit)
	p := db.ListMyAssignmentsCursorParams{
		States: states, Ascending: ascending, PageLimit: int32(limit + 1), InstitutionID: actor.InstitutionID,
		NowAt: pgTime(stamp(s.now())), CourseID: pgOptInt4(f.CourseID), Search: search,
	}
	if f.Cursor != "" {
		c, err := decodeCursor(f.Cursor)
		if err != nil {
			return nil, err
		}
		t, err := c.time()
		if err != nil {
			return nil, err
		}
		p.HasCursor, p.AfterDueAt, p.AfterID = true, pgTime(t), c.ID
	}
	ctx = scoped(ctx, actor)
	scope, err := s.resolveLearner(ctx, s.q, actor, f.WardID)
	if err != nil {
		return nil, err
	}
	page := &MyAssignmentPage{Items: []AssignmentItem{}, Learner: scope.learner, Wards: scope.wards, WardID: scope.wardID}
	if scope.learner == nil {
		return page, nil
	}
	p.StudentID = scope.learner.StudentID
	rows, err := s.q.ListMyAssignmentsCursor(ctx, p)
	if err != nil {
		return nil, fmt.Errorf("failed to list your homework: %w", err)
	}
	if len(rows) > limit {
		rows, page.HasMore = rows[:limit], true
	}
	for _, r := range rows {
		it := learnerItem(assignmentRow{
			ID: r.ID, Title: r.Title, Instructions: r.Instructions, AssignmentType: r.AssignmentType,
			AudienceType: r.AudienceType, CourseID: r.CourseID, CourseName: r.CourseName, CourseCode: r.CourseCode,
			AcademicTermID: r.AcademicTermID, DueAt: r.DueAt, UtcOffsetMinutes: r.UtcOffsetMinutes,
			AllowLateSubmissions: r.AllowLateSubmissions, LateCutoffAt: r.LateCutoffAt, SubmissionMode: r.SubmissionMode,
			MaxMarks: r.MaxMarks, Status: r.Status, PublishedAt: r.PublishedAt, CreatedByUserID: r.CreatedByUserID,
			CreatedByName: r.CreatedByName, CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt,
		})
		it.LearnerState = r.LearnerState
		if r.SubmissionID > 0 {
			it.MySubmission = &MySubmissionSummary{
				ID: r.SubmissionID, Status: r.SubmissionStatus, SubmittedAt: formatOptTime(r.SubmissionSubmittedAt),
				IsLate: r.SubmissionIsLate, HasFeedback: r.SubmissionHasFeedback, AttemptCount: r.SubmissionAttempts,
			}
			if r.SubmissionStatus == SubmissionGraded {
				it.MySubmission.MarksAwarded = optNumeric(r.SubmissionMarks)
			}
		}
		page.Items = append(page.Items, it)
	}
	if page.HasMore {
		last := rows[len(rows)-1]
		page.NextCursor = encodeCursor(pageCursor{At: formatTime(last.DueAt), ID: last.ID})
	}
	if err := decorateAssignments(ctx, s.q, actor.InstitutionID, page.Items, false); err != nil {
		return nil, err
	}
	return page, nil
}

// learnerItem is an assignment as its learners (and their guardians) read
// it: never its selectors, which may name other learners, nor what it
// allows its author.
func learnerItem(r assignmentRow) AssignmentItem {
	it := toAssignmentItem(Actor{}, r)
	it.CanEdit, it.CanGrade, it.CanDelete = false, false, false
	return it
}

// submitWindow says whether a learner may hand work in to an assignment now,
// whether it would be late, and why not when it may not.
func submitWindow(status, mode string, dueAt time.Time, allowLate bool, cutoff pgtype.Timestamptz, now time.Time) (ok, late bool, reason string) {
	switch {
	case mode == ModeNone:
		return false, false, "This assignment does not take submissions."
	case status != StatusPublished:
		return false, false, "This assignment is closed to submissions."
	case !now.After(dueAt):
		return true, false, ""
	case !allowLate:
		return false, true, "The deadline has passed."
	case cutoff.Valid && now.After(cutoff.Time):
		return false, true, "The late submission cutoff has passed."
	default:
		return true, true, ""
	}
}

// GetAssignment reads one assignment: for the board (with the work handed
// in, to those who may grade it), or for a learner or guardian (with the
// learner's own work). Anything else, including another learner's homework,
// is not found.
func (s *Service) GetAssignment(ctx context.Context, actor Actor, id int64, wardID *int64) (*AssignmentDetail, error) {
	if !hasHomework(actor) {
		return nil, forbidden("homework needs a homework permission")
	}
	ctx = scoped(ctx, actor)
	inst := actor.InstitutionID
	r, err := s.q.GetHomeworkAssignmentByID(ctx, db.GetHomeworkAssignmentByIDParams{ID: id, InstitutionID: inst})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("failed to load the assignment: %w", err)
	}
	if canBrowse(actor) {
		visible, err := boardVisible(ctx, s.q, actor, r)
		if err != nil {
			return nil, err
		}
		if visible {
			items := []AssignmentItem{toAssignmentItem(actor, r)}
			if err := decorateAssignments(ctx, s.q, inst, items, true); err != nil {
				return nil, err
			}
			return s.withDetailLimits(&AssignmentDetail{Assignment: items[0], Wards: []WardItem{}}), nil
		}
	}
	if !readsAsLearner(actor) {
		return nil, ErrNotFound
	}
	scope, err := s.resolveLearner(ctx, s.q, actor, wardID)
	if err != nil {
		return nil, err
	}
	if scope.learner == nil {
		return nil, ErrNotFound
	}
	visible, err := assignmentVisibleTo(ctx, s.q, inst, id, []int64{scope.learner.StudentID})
	if err != nil {
		return nil, err
	}
	if !visible {
		return nil, ErrNotFound
	}
	items := []AssignmentItem{learnerItem(r)}
	if err := decorateAssignments(ctx, s.q, inst, items, false); err != nil {
		return nil, err
	}
	out := &AssignmentDetail{Assignment: items[0], Learner: scope.learner, Wards: scope.wards}
	sub, err := s.learnerSubmission(ctx, s.q, inst, id, scope.learner.StudentID)
	if err != nil {
		return nil, err
	}
	out.Submission = sub
	now := s.now()
	ok, late, reason := submitWindow(r.Status, r.SubmissionMode, r.DueAt.Time, r.AllowLateSubmissions, r.LateCutoffAt, now)
	out.Assignment.LearnerState = learnerState(r, sub, now)
	if sub != nil {
		out.Assignment.MySubmission = &MySubmissionSummary{
			ID: sub.ID, Status: sub.Status, SubmittedAt: sub.SubmittedAt, IsLate: sub.IsLate,
			MarksAwarded: sub.MarksAwarded, HasFeedback: sub.TeacherFeedback != "", AttemptCount: sub.AttemptCount,
		}
	}
	switch {
	case !scope.learner.IsSelf:
		ok, reason = false, "Guardians can follow a ward's homework but not hand it in."
	case !actor.Has(rbac.HomeworkSubmit):
		ok, reason = false, "Your account cannot hand in homework."
	case ok && sub != nil && sub.Status == SubmissionGraded:
		ok, reason = false, "This work has been graded."
	}
	out.CanSubmit, out.LateNow, out.SubmitBlockedReason = ok, late && ok, reason
	return s.withDetailLimits(out), nil
}

// withDetailLimits fills in what an upload may be, as configured.
func (s *Service) withDetailLimits(d *AssignmentDetail) *AssignmentDetail {
	d.AllowedExtensions = storage.AllowedExtensions()
	d.MaxUploadBytes = s.limits.MaxUploadBytes
	d.MaxAttachments = MaxAttachments
	return d
}

// learnerState is where a learner stands with an assignment
// (homework_learner_state, in Go).
func learnerState(r assignmentRow, sub *SubmissionItem, now time.Time) string {
	switch {
	case r.SubmissionMode == ModeNone:
		return StateInfo
	case sub != nil && sub.Status == SubmissionGraded:
		return StateGraded
	case sub != nil && sub.Status == SubmissionReturned:
		return StateReturned
	case sub != nil && (sub.Status == SubmissionSubmitted || sub.Status == SubmissionResubmitted):
		return StateSubmitted
	case r.Status == StatusClosed || r.DueAt.Time.Before(now):
		return StateOverdue
	default:
		return StatePending
	}
}
