package homework

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/RahulKeyath/class-room-management-system/backend/internal/audit"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/db"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/rbac"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/tenant"
)

// submissionRow is the columns every submission read shares.
type submissionRow = db.GetSubmissionByIDRow

func toSubmissionItem(r submissionRow, forLearner bool) SubmissionItem {
	it := SubmissionItem{
		ID: r.ID, AssignmentID: r.AssignmentID, StudentID: r.StudentID, StudentName: r.StudentName,
		AdmissionNumber: r.AdmissionNumber, Status: r.Status, TextResponse: r.TextResponse,
		SubmittedAt: formatOptTime(r.SubmittedAt), IsLate: r.IsLate, MarksAwarded: optNumeric(r.MarksAwarded),
		TeacherFeedback: r.TeacherFeedback, GradedByUserID: optInt8(r.GradedByUserID), GradedByName: r.GradedByName,
		GradedAt: formatOptTime(r.GradedAt), AttemptCount: r.AttemptCount,
		CreatedAt: formatTime(r.CreatedAt), UpdatedAt: formatTime(r.UpdatedAt), Attachments: []AttachmentItem{},
	}
	if forLearner && r.Status != SubmissionGraded {
		// marks are the learner's once the work is graded, not while it is
		// back with them for another attempt
		it.MarksAwarded = nil
	}
	return it
}

// submissionAttachments fills in a submission's attachments.
func submissionAttachments(ctx context.Context, q *db.Queries, inst int32, it *SubmissionItem) error {
	rows, err := q.ListSubmissionAttachmentsByIDs(ctx, db.ListSubmissionAttachmentsByIDsParams{InstitutionID: inst, SubmissionIds: []int64{it.ID}})
	if err != nil {
		return fmt.Errorf("failed to load attachments: %w", err)
	}
	for _, r := range rows {
		it.Attachments = append(it.Attachments, attachmentItem(r.ID, r.AttachmentType, r.Label, r.ExternalUrl, r.FileObjectID, r.FileName, r.MimeType, r.ByteSize))
	}
	return nil
}

// learnerSubmission is a learner's own work on an assignment, nil when it
// has none.
func (s *Service) learnerSubmission(ctx context.Context, q *db.Queries, inst int32, assignmentID, studentID int64) (*SubmissionItem, error) {
	r, err := q.GetSubmissionByAssignmentAndStudent(ctx, db.GetSubmissionByAssignmentAndStudentParams{
		InstitutionID: inst, AssignmentID: assignmentID, StudentID: studentID,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("failed to load the submission: %w", err)
	}
	it := toSubmissionItem(submissionRow(r), true)
	if err := submissionAttachments(ctx, q, inst, &it); err != nil {
		return nil, err
	}
	return &it, nil
}

// checkSubmissionMode refuses work an assignment does not take. A draft
// needs nothing yet, but never what the mode excludes (a file-only
// assignment takes no written response and no links).
func checkSubmissionMode(mode, text string, atts []attachment, handIn bool) error {
	files := len(fileIDsOf(atts))
	switch mode {
	case ModeNone:
		return badState("this assignment does not take submissions")
	case ModeTextOnly:
		if len(atts) > 0 {
			return invalid("this assignment takes a written response only, without attachments")
		}
		if handIn && text == "" {
			return invalid("write your response before handing it in")
		}
	case ModeFileOnly:
		if text != "" {
			return invalid("this assignment takes files only, without a written response")
		}
		if files != len(atts) {
			return invalid("this assignment takes uploaded files only, without links")
		}
		if handIn && files == 0 {
			return invalid("attach at least one file before handing it in")
		}
	case ModeFileOrText:
		if handIn && text == "" && len(atts) == 0 {
			return invalid("write a response or attach your work before handing it in")
		}
	}
	return nil
}

// SaveSubmission saves a learner's own work on an assignment as a draft, or
// hands it in (again, after it was returned or before it is graded). Only
// an account with an active student record of its own hands work in: a
// guardian never does for a ward. The assignment must be the learner's,
// published, and open: before its deadline, or after it while late work is
// allowed and its cutoff has not passed (work handed in then is late).
// Graded work cannot change.
func (s *Service) SaveSubmission(ctx context.Context, actor Actor, assignmentID int64, in SubmissionInput) (*AssignmentDetail, error) {
	if !actor.Has(rbac.HomeworkSubmit) {
		return nil, forbidden("handing in homework needs the %s permission", rbac.HomeworkSubmit)
	}
	action := strings.TrimSpace(in.Action)
	if action == "" {
		action = ActionSubmit
	}
	if action != ActionSubmit && action != ActionDraft {
		return nil, invalid("action must be submit or draft")
	}
	text, err := cleanText("text_response", in.TextResponse, MaxTextResponseLen, false)
	if err != nil {
		return nil, err
	}
	atts, err := normalizeAttachments(in.Attachments)
	if err != nil {
		return nil, err
	}
	handIn := action == ActionSubmit
	var rel released
	err = tenant.WithTenantTx(ctx, s.pool, actor.InstitutionID, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		inst := actor.InstitutionID
		student, err := q.GetActiveStudentByUser(ctx, db.GetActiveStudentByUserParams{UserID: actor.UserID, InstitutionID: inst})
		if errors.Is(err, pgx.ErrNoRows) {
			return forbidden("only an enrolled learner hands in homework, and only their own")
		}
		if err != nil {
			return fmt.Errorf("failed to load your student record: %w", err)
		}
		a, err := q.GetHomeworkAssignmentForSubmission(ctx, db.GetHomeworkAssignmentForSubmissionParams{ID: assignmentID, InstitutionID: inst})
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return fmt.Errorf("failed to load the assignment: %w", err)
		}
		visible, err := assignmentVisibleTo(ctx, q, inst, assignmentID, []int64{student.ID})
		if err != nil {
			return err
		}
		if !visible {
			return ErrNotFound
		}
		now := stamp(s.now())
		ok, late, reason := submitWindow(a.Status, a.SubmissionMode, a.DueAt.Time, a.AllowLateSubmissions, a.LateCutoffAt, now)
		if !ok {
			return badState("%s", strings.TrimSuffix(reason, "."))
		}
		if err := checkSubmissionMode(a.SubmissionMode, text, atts, handIn); err != nil {
			return err
		}
		prior, err := q.GetSubmissionForUpdate(ctx, db.GetSubmissionForUpdateParams{InstitutionID: inst, AssignmentID: assignmentID, StudentID: student.ID})
		exists := err == nil
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return fmt.Errorf("failed to load your submission: %w", err)
		}
		status, attempts := SubmissionDraft, int32(0)
		var submittedAt pgtype.Timestamptz
		switch {
		case exists && prior.Status == SubmissionGraded:
			return badState("this work has been graded and can no longer change")
		case !handIn && exists && prior.Status != SubmissionDraft:
			return badState("work already handed in cannot go back to a draft")
		case !handIn:
		case !exists || prior.Status == SubmissionDraft:
			status, attempts, submittedAt = SubmissionSubmitted, 1, pgTime(now)
		default:
			status, attempts, submittedAt = SubmissionResubmitted, prior.AttemptCount+1, pgTime(now)
		}
		var ownerID int64
		var before []int64
		if exists {
			ownerID = prior.ID
			if before, err = submissionFiles(ctx, q, inst, prior.ID); err != nil {
				return err
			}
		}
		after := fileIDsOf(atts)
		pending, err := claimFiles(ctx, q, actor, OwnerSubmission, ownerID, after)
		if err != nil {
			return err
		}
		id, err := q.UpsertStudentSubmission(ctx, db.UpsertStudentSubmissionParams{
			InstitutionID: inst, AssignmentID: assignmentID, StudentID: student.ID, SubmittedByUserID: actor.UserID,
			Status: status, TextResponse: text, SubmittedAt: submittedAt, IsLate: handIn && late, AttemptCount: attempts,
		})
		if errors.Is(err, pgx.ErrNoRows) {
			return badState("this work has been graded and can no longer change")
		}
		if err != nil {
			return fmt.Errorf("failed to save your work: %w", err)
		}
		if err := q.DeleteSubmissionAttachments(ctx, db.DeleteSubmissionAttachmentsParams{SubmissionID: id, InstitutionID: inst}); err != nil {
			return fmt.Errorf("failed to clear attachments: %w", err)
		}
		if len(atts) > 0 {
			fileIDs, kinds, labels, urls, orders := attachmentColumns(atts)
			if err := q.InsertSubmissionAttachmentsBatch(ctx, db.InsertSubmissionAttachmentsBatchParams{
				SubmissionID: id, InstitutionID: inst, FileObjectIds: fileIDs, AttachmentTypes: kinds,
				Labels: labels, ExternalUrls: urls, SortOrders: orders,
			}); err != nil {
				return fmt.Errorf("failed to save attachments: %w", err)
			}
		}
		if err := attachFiles(ctx, q, inst, OwnerSubmission, id, pending); err != nil {
			return err
		}
		if err := releaseFiles(ctx, q, inst, dropped(before, after), &rel); err != nil {
			return err
		}
		action, summary := "homework.submission.draft_saved", fmt.Sprintf("%s saved a draft of %q", student.FullName, a.Title)
		if handIn {
			action = "homework.submission.submitted"
			summary = fmt.Sprintf("%s handed in %q (attempt %d)", student.FullName, a.Title, attempts)
			if late {
				summary += ", late"
			}
		}
		return audit.LogTx(ctx, q, audit.Event{
			InstitutionID: inst,
			Category:      audit.CategoryHomework,
			Action:        action,
			ResourceType:  "homework_submission",
			ResourceID:    audit.ID(id),
			ResourceLabel: a.Title,
			Summary:       summary,
			Metadata: map[string]any{
				"assignment_id": assignmentID, "student_id": student.ID, "status": status, "attempt_count": attempts,
				"is_late": handIn && late, "attachments": len(atts), "text_length": utf8.RuneCountInString(text),
			},
		})
	})
	if err != nil {
		return nil, err
	}
	s.purge(ctx, rel)
	return s.GetAssignment(ctx, actor, assignmentID, nil)
}

// submissionFiles is the files a submission's attachments hold.
func submissionFiles(ctx context.Context, q *db.Queries, inst int32, id int64) ([]int64, error) {
	rows, err := q.ListSubmissionAttachmentsByIDs(ctx, db.ListSubmissionAttachmentsByIDsParams{InstitutionID: inst, SubmissionIds: []int64{id}})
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

// reviewable loads an assignment whose work the actor reviews: its author's
// (homework.teach) or anyone's (homework.manage). Another teacher's is
// forbidden when the actor may see it on the board, else not found.
func (s *Service) reviewable(ctx context.Context, q *db.Queries, actor Actor, id int64) (assignmentRow, error) {
	r, err := q.GetHomeworkAssignmentByID(ctx, db.GetHomeworkAssignmentByIDParams{ID: id, InstitutionID: actor.InstitutionID})
	if errors.Is(err, pgx.ErrNoRows) {
		return r, ErrNotFound
	}
	if err != nil {
		return r, fmt.Errorf("failed to load the assignment: %w", err)
	}
	if mayChange(actor, r.CreatedByUserID) {
		return r, nil
	}
	visible, err := boardVisible(ctx, q, actor, r)
	if err != nil {
		return r, err
	}
	if !visible {
		return r, ErrNotFound
	}
	return r, forbidden("only the assignment's author or a homework manager reviews its submissions")
}

// ListSubmissions is a page of an assignment's roster, by name: every
// learner it expects (and anyone else who handed work in), with where each
// stands, and the roster's figures. A learner's draft is theirs alone: the
// roster shows it as missing.
func (s *Service) ListSubmissions(ctx context.Context, actor Actor, assignmentID int64, f RosterFilter) (*RosterPage, error) {
	if !canTeach(actor) {
		return nil, forbidden("reviewing homework needs the %s permission", rbac.HomeworkTeach)
	}
	if f.State != "" && !slices.Contains(RosterStates, f.State) {
		return nil, invalid("state must be one of %s", oneOf(RosterStates))
	}
	search, err := likePattern(f.Search)
	if err != nil {
		return nil, err
	}
	ctx = scoped(ctx, actor)
	inst := actor.InstitutionID
	if _, err := s.reviewable(ctx, s.q, actor, assignmentID); err != nil {
		return nil, err
	}
	limit := clampLimit(f.Limit)
	p := db.ListAssignmentExpectedRosterCursorParams{
		State: f.State, Search: search, PageLimit: int32(limit + 1), InstitutionID: inst, AssignmentID: assignmentID,
	}
	if f.Cursor != "" {
		c, err := decodeCursor(f.Cursor)
		if err != nil {
			return nil, err
		}
		p.HasCursor, p.AfterName, p.AfterID = true, c.Name, c.ID
	}
	rows, err := s.q.ListAssignmentExpectedRosterCursor(ctx, p)
	if err != nil {
		return nil, fmt.Errorf("failed to list submissions: %w", err)
	}
	page := &RosterPage{Items: []RosterEntry{}}
	if len(rows) > limit {
		rows, page.HasMore = rows[:limit], true
	}
	for _, r := range rows {
		e := RosterEntry{
			StudentID: r.StudentID, FullName: r.FullName, AdmissionNumber: r.AdmissionNumber, ClassName: r.ClassName,
			State: r.RosterState, AttemptCount: r.AttemptCount,
		}
		if r.RosterState != RosterMissing {
			id := r.SubmissionID
			e.SubmissionID, e.SubmissionStatus, e.IsLate = &id, r.SubmissionStatus, r.IsLate
			e.SubmittedAt, e.MarksAwarded, e.GradedAt = formatOptTime(r.SubmittedAt), optNumeric(r.MarksAwarded), formatOptTime(r.GradedAt)
		} else {
			e.AttemptCount = 0
		}
		page.Items = append(page.Items, e)
	}
	if page.HasMore {
		last := rows[len(rows)-1]
		page.NextCursor = encodeCursor(pageCursor{Name: last.FullName, ID: last.StudentID})
	}
	sum, err := s.q.GetAssignmentRosterSummary(ctx, db.GetAssignmentRosterSummaryParams{InstitutionID: inst, AssignmentID: assignmentID})
	if err != nil {
		return nil, fmt.Errorf("failed to summarise submissions: %w", err)
	}
	page.Summary = RosterSummary{
		Expected: sum.ExpectedCount, Submitted: sum.SubmittedCount, Late: sum.LateCount,
		Missing: sum.MissingCount, Returned: sum.ReturnedCount, Graded: sum.GradedCount,
	}
	return page, nil
}

// GetSubmission reads one learner's work handed in to an assignment the
// actor reviews.
func (s *Service) GetSubmission(ctx context.Context, actor Actor, assignmentID, submissionID int64) (*SubmissionItem, error) {
	if !canTeach(actor) {
		return nil, forbidden("reviewing homework needs the %s permission", rbac.HomeworkTeach)
	}
	ctx = scoped(ctx, actor)
	inst := actor.InstitutionID
	if _, err := s.reviewable(ctx, s.q, actor, assignmentID); err != nil {
		return nil, err
	}
	r, err := s.q.GetSubmissionByID(ctx, db.GetSubmissionByIDParams{InstitutionID: inst, ID: submissionID})
	if errors.Is(err, pgx.ErrNoRows) || err == nil && (r.AssignmentID != assignmentID || r.Status == SubmissionDraft) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("failed to load the submission: %w", err)
	}
	it := toSubmissionItem(r, false)
	if err := submissionAttachments(ctx, s.q, inst, &it); err != nil {
		return nil, err
	}
	return &it, nil
}

// GradeSubmission grades a learner's work (marks when the assignment is
// marked, and only then; and feedback), or returns it with feedback for
// another attempt.
// Only the assignment's author does, or anyone with homework.manage. The
// learner and their guardians are told each time.
func (s *Service) GradeSubmission(ctx context.Context, actor Actor, assignmentID, submissionID int64, in GradeInput) (*SubmissionItem, error) {
	if !canTeach(actor) {
		return nil, forbidden("grading homework needs the %s permission", rbac.HomeworkTeach)
	}
	action := strings.TrimSpace(in.Action)
	if action == "" {
		action = ActionGrade
	}
	if action != ActionGrade && action != ActionReturn {
		return nil, invalid("action must be grade or return")
	}
	feedback, err := cleanText("teacher_feedback", in.TeacherFeedback, MaxFeedbackLen, action == ActionReturn)
	if err != nil {
		return nil, err
	}
	err = tenant.WithTenantTx(ctx, s.pool, actor.InstitutionID, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		inst := actor.InstitutionID
		a, err := s.reviewable(ctx, q, actor, assignmentID)
		if err != nil {
			return err
		}
		if a.SubmissionMode == ModeNone {
			return badState("this assignment does not take submissions")
		}
		sub, err := q.GetSubmissionByIDForUpdate(ctx, db.GetSubmissionByIDForUpdateParams{InstitutionID: inst, ID: submissionID})
		if errors.Is(err, pgx.ErrNoRows) || err == nil && (sub.AssignmentID != assignmentID || sub.Status == SubmissionDraft) {
			return ErrNotFound
		}
		if err != nil {
			return fmt.Errorf("failed to load the submission: %w", err)
		}
		maxMarks := optNumeric(a.MaxMarks)
		var marks *float64
		status := SubmissionGraded
		if action == ActionReturn {
			if sub.Status == SubmissionReturned {
				return badState("this work is already back with the learner")
			}
			status = SubmissionReturned
		} else {
			switch {
			case maxMarks == nil:
				// an unmarked assignment is graded with feedback alone
				if in.MarksAwarded != nil {
					return invalid("marks_awarded must not be set: this assignment is not marked")
				}
			case in.MarksAwarded == nil:
				return invalid("marks_awarded is required: the assignment is out of %s", trimFloat(*maxMarks))
			default:
				if err := checkMarks("marks_awarded", *in.MarksAwarded, *maxMarks, false); err != nil {
					return err
				}
				marks = in.MarksAwarded
			}
		}
		if err := q.GradeOrReturnSubmission(ctx, db.GradeOrReturnSubmissionParams{
			Status: status, MarksAwarded: pgOptFloat(marks), TeacherFeedback: feedback,
			GradedByUserID: actor.UserID, InstitutionID: inst, ID: submissionID,
		}); err != nil {
			return fmt.Errorf("failed to grade the submission: %w", err)
		}
		if s.onFeedback != nil {
			if err := s.onFeedback(ctx, q, FeedbackNotice{
				InstitutionID: inst, AssignmentID: assignmentID, SubmissionID: submissionID, StudentID: sub.StudentID,
				AssignmentTitle: a.Title, CourseName: a.CourseName, Returned: action == ActionReturn,
				Marks: marks, MaxMarks: maxMarks, By: actor.UserID,
			}); err != nil {
				return err
			}
		}
		verb, auditAction := "Graded", "homework.submission.graded"
		if action == ActionReturn {
			verb, auditAction = "Returned", "homework.submission.returned"
		}
		summary := fmt.Sprintf("%s a submission to %q", verb, a.Title)
		if marks != nil {
			summary += ": " + trimFloat(*marks)
			if maxMarks != nil {
				summary += " / " + trimFloat(*maxMarks)
			}
		}
		return audit.LogTx(ctx, q, audit.Event{
			InstitutionID: inst,
			Category:      audit.CategoryHomework,
			Action:        auditAction,
			ResourceType:  "homework_submission",
			ResourceID:    audit.ID(submissionID),
			ResourceLabel: a.Title,
			Summary:       summary,
			Changes:       map[string]any{"status": map[string]any{"from": sub.Status, "to": status}},
			Metadata: map[string]any{
				"assignment_id": assignmentID, "student_id": sub.StudentID, "marks_awarded": marks,
				"max_marks": maxMarks, "has_feedback": feedback != "",
			},
		})
	})
	if err != nil {
		return nil, err
	}
	return s.GetSubmission(ctx, actor, assignmentID, submissionID)
}
