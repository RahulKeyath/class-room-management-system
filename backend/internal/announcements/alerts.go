package announcements

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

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
		LinkPath:       "/schedules",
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
	body := fmt.Sprintf("%s %s in %s on %s.%s Open Schedules for the details.",
		ev.Title, lead, scheduleWhere(ev), scheduleWhen(ev), scheduleDetails(ev))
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
