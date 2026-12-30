package announcements

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/RahulKeyath/class-room-management-system/backend/internal/db"
)

// Automated alerts are raised by other modules inside their own transactions
// (q is bound to it), so an alert commits with the change it reports, or not
// at all. Each has a dedupe key: raising it again updates it, and retracting
// it archives it, so a correction never leaves a stale alert behind.

// ResultPublishedEvent is an assessment whose results were released.
type ResultPublishedEvent struct {
	InstitutionID int32
	AssessmentID  int64
	Title         string
	CourseName    string
	GradeID       int32
	// SectionID is the assessment's section; nil for one set for its whole grade
	SectionID *int64
	// ReleasedBy is the account that released them
	ReleasedBy int64
}

// AttendanceSavedEvent is a register just saved for a section and day.
type AttendanceSavedEvent struct {
	InstitutionID int32
	SectionID     int64
	SectionName   string
	Date          time.Time
	MarkedBy      int64
	// StudentIDs are the students the register recorded
	StudentIDs []int64
}

func resultReleaseKey(assessmentID int64) string {
	return fmt.Sprintf("result_release:%d", assessmentID)
}

func absenceKey(sectionID, studentID int64, date time.Time) string {
	return fmt.Sprintf("attendance_absent:%d:%d:%s", sectionID, studentID, date.Format(time.DateOnly))
}

// clip cuts s to at most n characters.
func clip(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	r := []rune(s)
	return string(r[:n-1]) + "…"
}

func optionalUser(id int64) pgtype.Int8 {
	return pgtype.Int8{Int64: id, Valid: id > 0}
}

// NotifyResultsPublished tells an assessment's students and their guardians
// that its results are out: its section, or its whole grade. Released again
// after a withdrawal, the alert comes back as new.
func (s *Service) NotifyResultsPublished(ctx context.Context, q *db.Queries, ev ResultPublishedEvent) error {
	audience, target := AudienceGrades, TargetRef{Type: TargetGrade, ID: int64(ev.GradeID)}
	if ev.SectionID != nil {
		audience, target = AudienceSections, TargetRef{Type: TargetSection, ID: *ev.SectionID}
	}
	row, err := q.UpsertDedupedAnnouncement(ctx, db.UpsertDedupedAnnouncementParams{
		InstitutionID:  ev.InstitutionID,
		AuthorUserID:   optionalUser(ev.ReleasedBy),
		Kind:           KindResultRelease,
		Category:       CategoryExam,
		Priority:       PriorityNormal,
		Title:          clip("Results released: "+ev.Title, MaxTitleLen),
		Body:           fmt.Sprintf("The results of %s (%s) are out. Open Results to see the marks and how they count towards the report card.", ev.Title, ev.CourseName),
		AudienceType:   audience,
		RecipientGroup: RecipientsStudentsAndParents,
		LinkPath:       "/results",
		DedupeKey:      resultReleaseKey(ev.AssessmentID),
	})
	if err != nil {
		return fmt.Errorf("failed to raise the results alert: %w", err)
	}
	// The assessment's section or grade may have changed since an earlier release
	if err := replaceTargets(ctx, q, ev.InstitutionID, row.ID, []TargetRef{target}); err != nil {
		return err
	}
	return clearIfRevived(ctx, q, ev.InstitutionID, []int64{row.ID}, []string{row.PriorStatus})
}

// WithdrawResultsPublished retracts an assessment's results alert, as its
// results are withdrawn.
func (s *Service) WithdrawResultsPublished(ctx context.Context, q *db.Queries, institutionID int32, assessmentID int64) error {
	if err := q.ArchiveDedupedAnnouncements(ctx, db.ArchiveDedupedAnnouncementsParams{
		InstitutionID: institutionID, DedupeKeys: []string{resultReleaseKey(assessmentID)},
	}); err != nil {
		return fmt.Errorf("failed to retract the results alert: %w", err)
	}
	return nil
}

// SyncAttendanceAbsences brings a day's absence alerts in a section in line
// with its registers, for the students a register just recorded: one alert
// to the guardians of each student marked absent in any register of the day,
// and none for a student no longer absent in any (a corrected mark).
func (s *Service) SyncAttendanceAbsences(ctx context.Context, q *db.Queries, ev AttendanceSavedEvent) error {
	ids := slices.Clone(ev.StudentIDs)
	slices.Sort(ids)
	ids = slices.Compact(ids)
	if len(ids) == 0 {
		return nil
	}
	absent, err := q.ListAbsentStudentsOnDate(ctx, db.ListAbsentStudentsOnDateParams{
		InstitutionID: ev.InstitutionID, StudentIds: ids, SectionID: ev.SectionID, Date: pgtype.Date{Time: ev.Date, Valid: true},
	})
	if err != nil {
		return fmt.Errorf("failed to list absences: %w", err)
	}

	isAbsent := make(map[int64]bool, len(absent))
	studentOf := make(map[string]int64, len(absent))
	keys := make([]string, 0, len(absent))
	titles := make([]string, 0, len(absent))
	bodies := make([]string, 0, len(absent))
	for _, a := range absent {
		key := absenceKey(ev.SectionID, a.ID, ev.Date)
		isAbsent[a.ID], studentOf[key] = true, a.ID
		keys = append(keys, key)
		titles = append(titles, clip(fmt.Sprintf("%s was marked absent on %s", a.FullName, ev.Date.Format("Mon 2 Jan")), MaxTitleLen))
		bodies = append(bodies, fmt.Sprintf("%s was marked absent from %s on %s. If this is unexpected, please contact the school.",
			a.FullName, ev.SectionName, ev.Date.Format("Monday, 2 January 2006")))
	}
	if len(keys) > 0 {
		rows, err := q.UpsertDedupedStudentAlerts(ctx, db.UpsertDedupedStudentAlertsParams{
			InstitutionID:  ev.InstitutionID,
			AuthorUserID:   optionalUser(ev.MarkedBy),
			Kind:           KindAttendanceAlert,
			Category:       CategoryAttendance,
			Priority:       PriorityImportant,
			RecipientGroup: RecipientsParents,
			LinkPath:       "/attendance",
			DedupeKeys:     keys,
			Titles:         titles,
			Bodies:         bodies,
		})
		if err != nil {
			return fmt.Errorf("failed to raise absence alerts: %w", err)
		}
		annIDs := make([]int64, len(rows))
		types := make([]string, len(rows))
		students := make([]int64, len(rows))
		priors := make([]string, len(rows))
		for i, r := range rows {
			annIDs[i], types[i], students[i], priors[i] = r.ID, TargetStudent, studentOf[r.DedupeKey], r.PriorStatus
		}
		// An alert's one selector never changes, so only new ones need it
		if err := q.InsertAnnouncementTargetsBatch(ctx, db.InsertAnnouncementTargetsBatchParams{
			InstitutionID: ev.InstitutionID, AnnouncementIds: annIDs, TargetTypes: types, TargetIds: students,
		}); err != nil {
			return fmt.Errorf("failed to address absence alerts: %w", err)
		}
		if err := clearIfRevived(ctx, q, ev.InstitutionID, annIDs, priors); err != nil {
			return err
		}
	}

	var retract []string
	for _, id := range ids {
		if !isAbsent[id] {
			retract = append(retract, absenceKey(ev.SectionID, id, ev.Date))
		}
	}
	if len(retract) > 0 {
		if err := q.ArchiveDedupedAnnouncements(ctx, db.ArchiveDedupedAnnouncementsParams{
			InstitutionID: ev.InstitutionID, DedupeKeys: retract,
		}); err != nil {
			return fmt.Errorf("failed to retract absence alerts: %w", err)
		}
	}
	return nil
}

// clearIfRevived forgets the receipts of alerts that were archived before
// this raise (priors[i] is announcement ids[i]'s status before it): they are
// news again.
func clearIfRevived(ctx context.Context, q *db.Queries, inst int32, ids []int64, priors []string) error {
	var revived []int64
	for i, p := range priors {
		if p == StatusArchived {
			revived = append(revived, ids[i])
		}
	}
	if len(revived) == 0 {
		return nil
	}
	if err := q.ClearNotificationReceipts(ctx, db.ClearNotificationReceiptsParams{InstitutionID: inst, AnnouncementIds: revived}); err != nil {
		return fmt.Errorf("failed to reset alert receipts: %w", err)
	}
	return nil
}

// ScheduleEventNotice is a booked test, exam or event (package scheduling)
// its recipients are to be told of: confirmed, changed while confirmed, or
// cancelled. Its audience and targets are the booking's own.
type ScheduleEventNotice struct {
	InstitutionID int32
	EventID       int64
	// EventType is test, exam or event
	EventType     string
	Title         string
	VenueName     string
	VenueBuilding string
	VenueFloor    string
	StartsAt      time.Time
	EndsAt        time.Time
	// UTCOffsetMinutes is the booker's UTC offset, which times are worded in
	UTCOffsetMinutes int32
	CourseName       string
	SupervisorName   string
	AudienceType     string
	RecipientGroup   string
	Targets          []TargetRef
	// ScheduleChanged: its time or venue moved, or it was cancelled, since
	// its recipients were last told
	ScheduleChanged bool
	// Reason is a cancellation's reason, "" for none
	Reason string
	// By is the account that made the change
	By int64
}

func scheduleKey(eventID int64) string {
	return fmt.Sprintf("schedule_event:%d", eventID)
}

var scheduleNouns = map[string]string{"test": "Test", "exam": "Exam", "event": "Event"}

func scheduleNoun(eventType string) string {
	if n, ok := scheduleNouns[eventType]; ok {
		return n
	}
	return "Event"
}

// scheduleLink is where a booking's alert leads, and what its body tells the
// reader to open: a test or exam opens itself on the exams page
// (/exams?event=<id>, the one link with a query the portal accepts), events
// the events page.
func scheduleLink(eventType string, eventID int64) (path, page string) {
	if eventType == "test" || eventType == "exam" {
		if eventID > 0 {
			return fmt.Sprintf("/exams?event=%d", eventID), "Exams"
		}
		return "/exams", "Exams"
	}
	return "/schedules", "Events"
}

// scheduleWhere is "Main Exam Hall (Academic Block, Ground floor)".
func scheduleWhere(ev ScheduleEventNotice) string {
	var parts []string
	if ev.VenueBuilding != "" {
		parts = append(parts, ev.VenueBuilding)
	}
	if ev.VenueFloor != "" {
		parts = append(parts, ev.VenueFloor+" floor")
	}
	if len(parts) == 0 {
		return ev.VenueName
	}
	return fmt.Sprintf("%s (%s)", ev.VenueName, strings.Join(parts, ", "))
}

// scheduleWhen is the booking's time in its booker's zone: "Monday, 7
// December 2026, 09:00–11:00 (UTC+05:30)".
func scheduleWhen(ev ScheduleEventNotice) string {
	label := "UTC"
	if m := ev.UTCOffsetMinutes; m != 0 {
		sign := '+'
		if m < 0 {
			sign, m = '-', -m
		}
		label = fmt.Sprintf("UTC%c%02d:%02d", sign, m/60, m%60)
	}
	zone := time.FixedZone(label, int(ev.UTCOffsetMinutes)*60)
	start, end := ev.StartsAt.In(zone), ev.EndsAt.In(zone)
	if start.Format(time.DateOnly) == end.Format(time.DateOnly) {
		return fmt.Sprintf("%s, %s–%s (%s)", start.Format("Monday, 2 January 2006"), start.Format("15:04"), end.Format("15:04"), label)
	}
	return fmt.Sprintf("%s – %s (%s)", start.Format("Monday, 2 January 2006 15:04"), end.Format("Monday, 2 January 2006 15:04"), label)
}

// scheduleDetails is the course and supervisor lines of a schedule alert.
func scheduleDetails(ev ScheduleEventNotice) string {
	var out string
	if ev.CourseName != "" {
		out += " Course: " + ev.CourseName + "."
	}
	if ev.SupervisorName != "" {
		out += " Supervisor: " + ev.SupervisorName + "."
	}
	return out
}

// raiseScheduleAlert publishes a booking's one alert (its dedupe key) to the
// booking's audience. A changed plan is news again: who read the alert is
// forgotten and it is published anew, so neither a receipt nor "mark all as
// read" hides it.
func raiseScheduleAlert(ctx context.Context, q *db.Queries, ev ScheduleEventNotice, priority, title, body string, news bool) error {
	category := CategoryExam
	if ev.EventType == "event" {
		category = CategoryEvent
	}
	link, _ := scheduleLink(ev.EventType, ev.EventID)
	row, err := q.UpsertDedupedAnnouncement(ctx, db.UpsertDedupedAnnouncementParams{
		InstitutionID:  ev.InstitutionID,
		AuthorUserID:   optionalUser(ev.By),
		Kind:           KindSystem,
		Category:       category,
		Priority:       priority,
		Title:          clip(title, MaxTitleLen),
		Body:           clip(body, MaxBodyLen),
		AudienceType:   ev.AudienceType,
		RecipientGroup: ev.RecipientGroup,
		LinkPath:       link,
		DedupeKey:      scheduleKey(ev.EventID),
	})
	if err != nil {
		return fmt.Errorf("failed to raise the schedule alert: %w", err)
	}
	// The booking's audience may have changed since it was last raised
	if err := replaceTargets(ctx, q, ev.InstitutionID, row.ID, ev.Targets); err != nil {
		return err
	}
	if news && row.PriorStatus != "" {
		if err := q.ClearNotificationReceipts(ctx, db.ClearNotificationReceiptsParams{InstitutionID: ev.InstitutionID, AnnouncementIds: []int64{row.ID}}); err != nil {
			return fmt.Errorf("failed to reset alert receipts: %w", err)
		}
		if err := q.RepublishAnnouncement(ctx, db.RepublishAnnouncementParams{InstitutionID: ev.InstitutionID, ID: row.ID}); err != nil {
			return fmt.Errorf("failed to republish the schedule alert: %w", err)
		}
		return nil
	}
	return clearIfRevived(ctx, q, ev.InstitutionID, []int64{row.ID}, []string{row.PriorStatus})
}

// NotifyScheduleEvent tells a confirmed booking's audience when and where it
// is: "Exam scheduled: …", or "Exam rescheduled: …" when its time or venue
// moved, which is unread news again even for those who read the first.
func (s *Service) NotifyScheduleEvent(ctx context.Context, q *db.Queries, ev ScheduleEventNotice) error {
	noun := scheduleNoun(ev.EventType)
	priority := PriorityNormal
	if ev.EventType == "exam" {
		priority = PriorityImportant
	}
	verb, lead := "scheduled", "is scheduled"
	if ev.ScheduleChanged {
		verb, lead = "rescheduled", "has been rescheduled. It is now"
	}
	_, page := scheduleLink(ev.EventType, ev.EventID)
	body := fmt.Sprintf("%s %s in %s on %s.%s Open %s for the details.",
		ev.Title, lead, scheduleWhere(ev), scheduleWhen(ev), scheduleDetails(ev), page)
	return raiseScheduleAlert(ctx, q, ev, priority, fmt.Sprintf("%s %s: %s", noun, verb, ev.Title), body, ev.ScheduleChanged)
}

// NotifyScheduleCancelled turns a booking's alert into its cancellation:
// "Cancelled: …", important, with the reason given, and unread news again.
func (s *Service) NotifyScheduleCancelled(ctx context.Context, q *db.Queries, ev ScheduleEventNotice) error {
	body := fmt.Sprintf("%s (%s, %s in %s) has been cancelled.",
		ev.Title, strings.ToLower(scheduleNoun(ev.EventType)), scheduleWhen(ev), scheduleWhere(ev))
	if ev.Reason != "" {
		body += " Reason: " + ev.Reason + "."
	}
	return raiseScheduleAlert(ctx, q, ev, PriorityImportant, "Cancelled: "+ev.Title, body, true)
}

// WithdrawScheduleEvent retracts a booking's alert as the booking is deleted
// for good, archiving it whatever it last said (scheduled, rescheduled or
// cancelled), so no recipient opens a notice of a booking that is gone.
func (s *Service) WithdrawScheduleEvent(ctx context.Context, q *db.Queries, institutionID int32, eventID int64) error {
	if err := q.ArchiveDedupedAnnouncements(ctx, db.ArchiveDedupedAnnouncementsParams{
		InstitutionID: institutionID, DedupeKeys: []string{scheduleKey(eventID)},
	}); err != nil {
		return fmt.Errorf("failed to retract the schedule alert: %w", err)
	}
	return nil
}

// ── Homework and learning resources ─────────────────────────────────

// HomeworkAssignmentNotice is a published assignment (package homework) its
// learners and their guardians are to be told of. Its audience and targets
// are the assignment's own: grades, sections or students.
type HomeworkAssignmentNotice struct {
	InstitutionID  int32
	AssignmentID   int64
	AssignmentType string
	Title          string
	CourseName     string
	DueAt          time.Time
	// UTCOffsetMinutes is the author's offset, which the due time is worded in
	UTCOffsetMinutes int32
	AudienceType     string
	Targets          []TargetRef
	// DueChanged: its due time moved since its learners were told, which
	// makes it unread news again (unless SyncOnly)
	DueChanged bool
	// SyncOnly: bring an alert already raised in line with the assignment
	// (reviving it if archived) without telling anyone anew; with none
	// raised yet, raise nothing
	SyncOnly bool
	// By is the account that published or changed it
	By int64
}

// HomeworkFeedbackNotice is a learner's work graded, or returned for
// another attempt: news for the learner and their guardians alone.
type HomeworkFeedbackNotice struct {
	InstitutionID   int32
	AssignmentID    int64
	SubmissionID    int64
	StudentID       int64
	AssignmentTitle string
	CourseName      string
	// Returned: sent back for resubmission rather than graded
	Returned bool
	// Marks and MaxMarks, when the assignment is marked
	Marks    *float64
	MaxMarks *float64
	By       int64
}

// LearningResourceNotice is a published learning resource its audience is
// to be told of (a school-wide one has no targets).
type LearningResourceNotice struct {
	InstitutionID int32
	ResourceID    int64
	ResourceType  string
	Title         string
	CourseName    string
	AudienceType  string
	Targets       []TargetRef
	// SyncOnly: update an alert already raised, never raise a new one
	SyncOnly bool
	By       int64
}

func homeworkAssignmentKey(id int64) string { return fmt.Sprintf("homework_assignment:%d", id) }

func homeworkFeedbackKey(submissionID int64) string {
	return fmt.Sprintf("homework_feedback:%d", submissionID)
}

func learningResourceKey(id int64) string { return fmt.Sprintf("learning_resource:%d", id) }

// HomeworkAssignmentLink is where an assignment's alerts lead: the homework
// page, opened on the assignment (a query form the portal's deep links
// accept), or the page alone for an id that names none.
func HomeworkAssignmentLink(id int64) string {
	if id <= 0 {
		return "/homework"
	}
	return fmt.Sprintf("/homework?assignment=%d", id)
}

// LearningResourceLink is where a resource's alert leads.
func LearningResourceLink(id int64) string {
	if id <= 0 {
		return "/homework"
	}
	return fmt.Sprintf("/homework?resource=%d", id)
}

var homeworkNouns = map[string]string{"homework": "Homework", "assignment": "Assignment", "project": "Project", "worksheet": "Worksheet"}

func homeworkNoun(assignmentType string) string {
	if n, ok := homeworkNouns[assignmentType]; ok {
		return n
	}
	return "Homework"
}

// homeworkDue is "Friday, 11 December 2026, 17:00 (UTC+05:30)".
func homeworkDue(at time.Time, offsetMinutes int32) string {
	label := "UTC"
	if m := offsetMinutes; m != 0 {
		sign := '+'
		if m < 0 {
			sign, m = '-', -m
		}
		label = fmt.Sprintf("UTC%c%02d:%02d", sign, m/60, m%60)
	}
	local := at.In(time.FixedZone(label, int(offsetMinutes)*60))
	return fmt.Sprintf("%s (%s)", local.Format("Monday, 2 January 2006, 15:04"), label)
}

// formatMarks is 7.5 as "7.5" and 8 as "8".
func formatMarks(v float64) string {
	return strings.TrimSuffix(strings.TrimRight(fmt.Sprintf("%.2f", v), "0"), ".")
}

// upsertOrSyncDeduped raises a deduped alert (p), or with syncOnly only
// brings one already raised in line with p: ok is false when there is none,
// and nothing was written. priorStatus is the alert's status before ("" for
// one just inserted).
func upsertOrSyncDeduped(ctx context.Context, q *db.Queries, p db.UpsertDedupedAnnouncementParams, syncOnly bool) (id int64, priorStatus string, ok bool, err error) {
	if !syncOnly {
		row, err := q.UpsertDedupedAnnouncement(ctx, p)
		return row.ID, row.PriorStatus, err == nil, err
	}
	row, err := q.SyncExistingDedupedAnnouncement(ctx, db.SyncExistingDedupedAnnouncementParams{
		AuthorUserID: p.AuthorUserID, Kind: p.Kind, Category: p.Category, Priority: p.Priority,
		Title: p.Title, Body: p.Body, AudienceType: p.AudienceType, RecipientGroup: p.RecipientGroup,
		LinkPath: p.LinkPath, InstitutionID: p.InstitutionID, DedupeKey: p.DedupeKey,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, "", false, nil
	}
	return row.ID, row.PriorStatus, err == nil, err
}

// raiseHomeworkAlert publishes one deduped alert of the homework page to an
// audience. news makes it unread again for whoever read it before, even
// under "mark all as read". syncOnly updates the alert only if it was raised
// before (an archived one is revived, its old receipts forgotten), never
// raising a new one and never making a live one news again.
func raiseHomeworkAlert(ctx context.Context, q *db.Queries, inst int32, by int64, key, link, priority, title, body,
	audience string, targets []TargetRef, syncOnly, news bool) error {
	id, prior, ok, err := upsertOrSyncDeduped(ctx, q, db.UpsertDedupedAnnouncementParams{
		InstitutionID:  inst,
		AuthorUserID:   optionalUser(by),
		Kind:           KindSystem,
		Category:       CategoryAcademic,
		Priority:       priority,
		Title:          clip(title, MaxTitleLen),
		Body:           clip(body, MaxBodyLen),
		AudienceType:   audience,
		RecipientGroup: RecipientsStudentsAndParents,
		LinkPath:       link,
		DedupeKey:      key,
	}, syncOnly)
	if err != nil {
		return fmt.Errorf("failed to raise the homework alert: %w", err)
	}
	if !ok {
		// never raised (published without telling anyone): stays silent
		return nil
	}
	if err := replaceTargets(ctx, q, inst, id, targets); err != nil {
		return err
	}
	if news && !syncOnly && prior != "" {
		if err := q.ClearNotificationReceipts(ctx, db.ClearNotificationReceiptsParams{InstitutionID: inst, AnnouncementIds: []int64{id}}); err != nil {
			return fmt.Errorf("failed to reset alert receipts: %w", err)
		}
		if err := q.RepublishAnnouncement(ctx, db.RepublishAnnouncementParams{InstitutionID: inst, ID: id}); err != nil {
			return fmt.Errorf("failed to republish the homework alert: %w", err)
		}
		return nil
	}
	return clearIfRevived(ctx, q, inst, []int64{id}, []string{prior})
}

// NotifyHomeworkAssignment tells an assignment's learners and their
// guardians what is set and when it is due: "Homework set: …", or "Due date
// changed: …" (unread news again) when its due time moved. With SyncOnly the
// alert already raised takes the new wording and audience quietly.
func (s *Service) NotifyHomeworkAssignment(ctx context.Context, q *db.Queries, ev HomeworkAssignmentNotice) error {
	noun := homeworkNoun(ev.AssignmentType)
	title := fmt.Sprintf("%s set: %s", noun, ev.Title)
	lead := "has been set"
	if ev.DueChanged {
		title = "Due date changed: " + ev.Title
		lead = "has a new due date. It is now"
	}
	course := ""
	if ev.CourseName != "" {
		course = " (" + ev.CourseName + ")"
	}
	body := fmt.Sprintf("%s %s%s %s due %s. Open Homework for the instructions and to hand it in.",
		noun, ev.Title, course, lead, homeworkDue(ev.DueAt, ev.UTCOffsetMinutes))
	if ev.DueChanged {
		body = fmt.Sprintf("%s %s%s %s due %s. Open Homework for the details.",
			noun, ev.Title, course, lead, homeworkDue(ev.DueAt, ev.UTCOffsetMinutes))
	}
	return raiseHomeworkAlert(ctx, q, ev.InstitutionID, ev.By, homeworkAssignmentKey(ev.AssignmentID),
		HomeworkAssignmentLink(ev.AssignmentID), PriorityNormal, title, body, ev.AudienceType, ev.Targets,
		ev.SyncOnly, ev.DueChanged && !ev.SyncOnly)
}

// WithdrawHomeworkAssignment retracts an assignment's alert, as it is
// archived or deleted, and the feedback alerts of its submissions with it
// when they are given.
func (s *Service) WithdrawHomeworkAssignment(ctx context.Context, q *db.Queries, institutionID int32, assignmentID int64, submissionIDs ...int64) error {
	keys := []string{homeworkAssignmentKey(assignmentID)}
	for _, id := range submissionIDs {
		keys = append(keys, homeworkFeedbackKey(id))
	}
	if err := q.ArchiveDedupedAnnouncements(ctx, db.ArchiveDedupedAnnouncementsParams{
		InstitutionID: institutionID, DedupeKeys: keys,
	}); err != nil {
		return fmt.Errorf("failed to retract the homework alert: %w", err)
	}
	return nil
}

// NotifyHomeworkFeedback tells a learner and their guardians that the work
// was graded ("Homework graded: …", with the marks) or returned for another
// attempt; either is unread news again each time it happens.
func (s *Service) NotifyHomeworkFeedback(ctx context.Context, q *db.Queries, ev HomeworkFeedbackNotice) error {
	title := "Homework graded: " + ev.AssignmentTitle
	body := fmt.Sprintf("%s has been graded.", ev.AssignmentTitle)
	priority := PriorityNormal
	if ev.Returned {
		title = "Returned for resubmission: " + ev.AssignmentTitle
		body = fmt.Sprintf("%s has been returned for another attempt.", ev.AssignmentTitle)
		priority = PriorityImportant
	}
	if ev.CourseName != "" {
		body = strings.TrimSuffix(body, ".") + " (" + ev.CourseName + ")."
	}
	if !ev.Returned && ev.Marks != nil {
		if ev.MaxMarks != nil {
			body += fmt.Sprintf(" Marks: %s / %s.", formatMarks(*ev.Marks), formatMarks(*ev.MaxMarks))
		} else {
			body += fmt.Sprintf(" Marks: %s.", formatMarks(*ev.Marks))
		}
	}
	body += " Open Homework to read the teacher's feedback."
	return raiseHomeworkAlert(ctx, q, ev.InstitutionID, ev.By, homeworkFeedbackKey(ev.SubmissionID),
		HomeworkAssignmentLink(ev.AssignmentID), priority, title, body, AudienceIndividuals,
		[]TargetRef{{Type: TargetStudent, ID: ev.StudentID}}, false, true)
}

var resourceNouns = map[string]string{
	"notes": "Notes", "slides": "Slides", "worksheet": "Worksheet", "reading": "Reading",
	"video_link": "Video", "reference_link": "Reference link", "past_paper": "Past paper", "other": "Resource",
}

// NotifyLearningResource tells a resource's audience it has been shared, or
// with SyncOnly brings the alert already raised in line with it quietly.
func (s *Service) NotifyLearningResource(ctx context.Context, q *db.Queries, ev LearningResourceNotice) error {
	noun, ok := resourceNouns[ev.ResourceType]
	if !ok {
		noun = "Resource"
	}
	body := fmt.Sprintf("%s has been shared with you", ev.Title)
	if ev.CourseName != "" {
		body += " for " + ev.CourseName
	}
	body += ". Open Homework & Resources to view it."
	return raiseHomeworkAlert(ctx, q, ev.InstitutionID, ev.By, learningResourceKey(ev.ResourceID),
		LearningResourceLink(ev.ResourceID), PriorityNormal, fmt.Sprintf("New %s: %s", strings.ToLower(noun), ev.Title), body,
		ev.AudienceType, ev.Targets, ev.SyncOnly, false)
}

// WithdrawLearningResource retracts a resource's alert, as it is archived or
// deleted.
func (s *Service) WithdrawLearningResource(ctx context.Context, q *db.Queries, institutionID int32, resourceID int64) error {
	if err := q.ArchiveDedupedAnnouncements(ctx, db.ArchiveDedupedAnnouncementsParams{
		InstitutionID: institutionID, DedupeKeys: []string{learningResourceKey(resourceID)},
	}); err != nil {
		return fmt.Errorf("failed to retract the resource alert: %w", err)
	}
	return nil
}

// ── Staff attendance ───────────────────────────────────────────────

// StaffLeaveNotice is a leave application (package staffattendance) its
// deciders are to be told of.
type StaffLeaveNotice struct {
	InstitutionID  int32
	LeaveID        int64
	StaffName      string
	LeaveTypeName  string
	StartDate      time.Time
	EndDate        time.Time
	IsHalfDay      bool
	HalfDaySession string
	DaysCount      float64
	Reason         string
	// RecipientUserIDs are the accounts that may decide it (the applicant
	// is never among them)
	RecipientUserIDs []int64
	By               int64
}

// StaffLeaveDecisionNotice is a leave approved, rejected, or cancelled by
// someone else, which its applicant is to be told of.
type StaffLeaveDecisionNotice struct {
	InstitutionID  int32
	LeaveID        int64
	StaffUserID    int64
	LeaveTypeName  string
	StartDate      time.Time
	EndDate        time.Time
	IsHalfDay      bool
	HalfDaySession string
	DaysCount      float64
	// Decision is approved, rejected or cancelled
	Decision string
	Note     string
	By       int64
}

// StaffSubstituteNotice is a class period a substitute is to be told they cover.
type StaffSubstituteNotice struct {
	InstitutionID    int32
	CoverageID       int64
	SubstituteUserID int64
	Date             time.Time
	PeriodName       string
	StartTime        string
	EndTime          string
	SectionName      string
	CourseName       string
	RoomNumber       string
	AbsentName       string
	// Reassigned: given anew (another substitute, or reinstated)
	Reassigned bool
	By         int64
}

// Staff attendance alerts a change may take back.
const (
	// StaffAlertLeaveSubmitted is a leave's request alert to its deciders
	StaffAlertLeaveSubmitted = "leave_submitted"
	// StaffAlertLeaveDecision is a leave's decision alert to its applicant
	StaffAlertLeaveDecision = "leave_decision"
	// StaffAlertSubstituteAssigned is a cover's alert to its substitute
	StaffAlertSubstituteAssigned = "substitute_assigned"
)

// StaffAlertRef names one staff attendance alert: its kind and its leave's
// or cover's id.
type StaffAlertRef struct {
	Kind string
	ID   int64
}

func staffLeaveSubmittedKey(id int64) string { return fmt.Sprintf("staff_leave_submitted:%d", id) }
func staffLeaveDecisionKey(id int64) string  { return fmt.Sprintf("staff_leave_decision:%d", id) }
func staffSubAssignedKey(id int64) string    { return fmt.Sprintf("staff_sub_assigned:%d", id) }

// StaffLeaveLink is where a leave's alerts lead: the staff attendance page,
// opened on the leave.
func StaffLeaveLink(id int64) string {
	if id <= 0 {
		return "/staff-attendance"
	}
	return fmt.Sprintf("/staff-attendance?leave=%d", id)
}

// StaffCoveragesLink is where a substitute's alert leads.
const StaffCoveragesLink = "/staff-attendance?tab=coverages"

// staffLeaveSpan is "Mon 2 Mar 2026", "Mon 2 Mar 2026 (morning)" or
// "Mon 2 Mar – Fri 6 Mar 2026", with its working days.
func staffLeaveSpan(start, end time.Time, halfDay bool, session string, days float64) string {
	const dayFmt = "Mon 2 Jan 2006"
	var span string
	switch {
	case halfDay:
		span = fmt.Sprintf("%s (%s half day)", start.Format(dayFmt), session)
	case start.Equal(end):
		span = start.Format(dayFmt)
	case start.Year() == end.Year():
		span = fmt.Sprintf("%s – %s", start.Format("Mon 2 Jan"), end.Format(dayFmt))
	default:
		span = fmt.Sprintf("%s – %s", start.Format(dayFmt), end.Format(dayFmt))
	}
	if halfDay {
		return span
	}
	unit := "working days"
	if days == 1 {
		unit = "working day"
	}
	return fmt.Sprintf("%s, %s %s", span, formatMarks(days), unit)
}

// raiseStaffAlert publishes one deduped staff attendance alert to the
// accounts named (none: it is archived, being for no one). news makes it
// unread again for whoever read it before, and republishes it.
func raiseStaffAlert(ctx context.Context, q *db.Queries, inst int32, by int64, key, link, priority, title, body string,
	userIDs []int64, news bool) error {
	targets := make([]TargetRef, 0, len(userIDs))
	seen := make(map[int64]bool, len(userIDs))
	for _, id := range userIDs {
		if id > 0 && !seen[id] {
			seen[id] = true
			targets = append(targets, TargetRef{Type: TargetUser, ID: id})
		}
	}
	if len(targets) == 0 {
		if err := q.ArchiveDedupedAnnouncements(ctx, db.ArchiveDedupedAnnouncementsParams{InstitutionID: inst, DedupeKeys: []string{key}}); err != nil {
			return fmt.Errorf("failed to retract the staff attendance alert: %w", err)
		}
		return nil
	}
	row, err := q.UpsertDedupedAnnouncement(ctx, db.UpsertDedupedAnnouncementParams{
		InstitutionID:  inst,
		AuthorUserID:   optionalUser(by),
		Kind:           KindSystem,
		Category:       CategoryAttendance,
		Priority:       priority,
		Title:          clip(title, MaxTitleLen),
		Body:           clip(body, MaxBodyLen),
		AudienceType:   AudienceIndividuals,
		RecipientGroup: RecipientsAll,
		LinkPath:       link,
		DedupeKey:      key,
	})
	if err != nil {
		return fmt.Errorf("failed to raise the staff attendance alert: %w", err)
	}
	if err := replaceTargets(ctx, q, inst, row.ID, targets); err != nil {
		return err
	}
	if news && row.PriorStatus != "" {
		if err := q.ClearNotificationReceipts(ctx, db.ClearNotificationReceiptsParams{InstitutionID: inst, AnnouncementIds: []int64{row.ID}}); err != nil {
			return fmt.Errorf("failed to reset alert receipts: %w", err)
		}
		if err := q.RepublishAnnouncement(ctx, db.RepublishAnnouncementParams{InstitutionID: inst, ID: row.ID}); err != nil {
			return fmt.Errorf("failed to republish the staff attendance alert: %w", err)
		}
		return nil
	}
	return clearIfRevived(ctx, q, inst, []int64{row.ID}, []string{row.PriorStatus})
}

// NotifyStaffLeaveSubmitted tells the institution's leave managers (the
// applicant left out) that leave awaits their decision.
func (s *Service) NotifyStaffLeaveSubmitted(ctx context.Context, q *db.Queries, ev StaffLeaveNotice) error {
	title := fmt.Sprintf("Leave request: %s", ev.StaffName)
	body := fmt.Sprintf("%s has applied for %s: %s.", ev.StaffName, ev.LeaveTypeName,
		staffLeaveSpan(ev.StartDate, ev.EndDate, ev.IsHalfDay, ev.HalfDaySession, ev.DaysCount))
	if r := strings.TrimSpace(ev.Reason); r != "" {
		body += " Reason: " + clip(strings.Join(strings.Fields(r), " "), 300)
	}
	body += " Open Staff Attendance to approve or reject it."
	return raiseStaffAlert(ctx, q, ev.InstitutionID, ev.By, staffLeaveSubmittedKey(ev.LeaveID), StaffLeaveLink(ev.LeaveID),
		PriorityNormal, title, body, ev.RecipientUserIDs, false)
}

// NotifyStaffLeaveDecision tells an applicant their leave was approved
// (normal), rejected (important), or cancelled by a manager (important):
// unread news each time.
func (s *Service) NotifyStaffLeaveDecision(ctx context.Context, q *db.Queries, ev StaffLeaveDecisionNotice) error {
	span := staffLeaveSpan(ev.StartDate, ev.EndDate, ev.IsHalfDay, ev.HalfDaySession, ev.DaysCount)
	priority := PriorityImportant
	var title, body string
	switch ev.Decision {
	case "approved":
		priority = PriorityNormal
		title = "Leave approved: " + ev.LeaveTypeName
		body = fmt.Sprintf("Your %s for %s has been approved.", ev.LeaveTypeName, span)
	case "rejected":
		title = "Leave rejected: " + ev.LeaveTypeName
		body = fmt.Sprintf("Your %s for %s has been rejected.", ev.LeaveTypeName, span)
	default:
		title = "Leave cancelled: " + ev.LeaveTypeName
		body = fmt.Sprintf("Your %s for %s has been cancelled by a leave manager.", ev.LeaveTypeName, span)
	}
	if n := strings.TrimSpace(ev.Note); n != "" {
		body += " Note: " + clip(strings.Join(strings.Fields(n), " "), 300)
	}
	return raiseStaffAlert(ctx, q, ev.InstitutionID, ev.By, staffLeaveDecisionKey(ev.LeaveID), StaffLeaveLink(ev.LeaveID),
		priority, title, body, []int64{ev.StaffUserID}, true)
}

// NotifyStaffSubstituteAssigned tells a substitute which class they cover:
// its course, section, period and time, and room. Given anew, it is unread
// news again.
func (s *Service) NotifyStaffSubstituteAssigned(ctx context.Context, q *db.Queries, ev StaffSubstituteNotice) error {
	title := fmt.Sprintf("Substitute duty: %s, %s", ev.SectionName, ev.Date.Format("Mon 2 Jan"))
	when := ev.PeriodName
	if ev.StartTime != "" && ev.EndTime != "" {
		when = fmt.Sprintf("%s (%s–%s)", ev.PeriodName, ev.StartTime, ev.EndTime)
	}
	body := fmt.Sprintf("You are covering %s for %s on %s, %s", ev.CourseName, ev.SectionName, ev.Date.Format("Monday, 2 January 2006"), when)
	if ev.RoomNumber != "" {
		body += ", room " + ev.RoomNumber
	}
	if ev.AbsentName != "" {
		body += ", in place of " + ev.AbsentName
	}
	body += ". Open Staff Attendance for your duties."
	return raiseStaffAlert(ctx, q, ev.InstitutionID, ev.By, staffSubAssignedKey(ev.CoverageID), StaffCoveragesLink,
		PriorityImportant, title, body, []int64{ev.SubstituteUserID}, true)
}

// WithdrawStaffAttendanceAlert retracts staff attendance alerts that no
// longer hold: a leave request decided or cancelled, a cover cancelled.
func (s *Service) WithdrawStaffAttendanceAlert(ctx context.Context, q *db.Queries, institutionID int32, refs ...StaffAlertRef) error {
	keys := make([]string, 0, len(refs))
	for _, r := range refs {
		switch r.Kind {
		case StaffAlertLeaveSubmitted:
			keys = append(keys, staffLeaveSubmittedKey(r.ID))
		case StaffAlertLeaveDecision:
			keys = append(keys, staffLeaveDecisionKey(r.ID))
		case StaffAlertSubstituteAssigned:
			keys = append(keys, staffSubAssignedKey(r.ID))
		default:
			return fmt.Errorf("unknown staff attendance alert %q", r.Kind)
		}
	}
	if len(keys) == 0 {
		return nil
	}
	if err := q.ArchiveDedupedAnnouncements(ctx, db.ArchiveDedupedAnnouncementsParams{InstitutionID: institutionID, DedupeKeys: keys}); err != nil {
		return fmt.Errorf("failed to retract the staff attendance alert: %w", err)
	}
	return nil
}
