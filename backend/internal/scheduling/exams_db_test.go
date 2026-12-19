package scheduling

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/RahulKeyath/class-room-management-system/backend/internal/db"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/rbac"
)

// event is a school-wide campus event of a venue, from and to local times.
func event(title string, venue int64, from, to string) ScheduleInput {
	return ScheduleInput{
		EventType: TypeEvent, Title: title, VenueID: venue, StartsAt: from, EndsAt: to,
		AudienceType: AudienceSchool, RecipientGroup: RecipientsAll,
	}
}

// custom is an account of the campus holding exactly perms (a custom role).
func (c campus) custom(user int64, perms ...rbac.Permission) Actor {
	return Actor{InstitutionID: c.id, UserID: user, Permissions: rbac.Of(perms...)}
}

func TestExamsAndEventsShareRoomsButNotBoards(t *testing.T) {
	owner, svc := setup(t)
	c := newCampus(t, owner)
	ctx := context.Background()
	m := c.manager()

	// One room, one booking at a time, whichever module books it
	paper := mustCreate(t, svc, m, exam("Physics paper", c.room101, c.at(0, 9, 0), c.at(0, 10, 0), sections(c.sa)))
	_, err := svc.Create(ctx, m, DomainEvents, event("Assembly", c.room101, c.at(0, 9, 30), c.at(0, 10, 30)))
	if got := conflictIDs(conflictOf(t, err, "an event over an exam")); !slices.Equal(got, []int64{paper.ID}) {
		t.Errorf("event conflicts = %v", got)
	}
	fair := mustCreate(t, svc, m, event("Book fair", c.room101, c.at(0, 10, 0), c.at(0, 12, 0)))
	_, err = svc.Create(ctx, m, DomainExams, exam("Chemistry paper", c.room101, c.at(0, 11, 0), c.at(0, 12, 0), sections(c.sa)))
	if got := conflictIDs(conflictOf(t, err, "an exam over an event")); !slices.Equal(got, []int64{fair.ID}) {
		t.Errorf("exam conflicts = %v", got)
	}

	// Each module takes its own types only
	if _, err := svc.Create(ctx, m, DomainExams, event("Fete", c.hall, c.at(2, 9, 0), c.at(2, 10, 0))); !errors.Is(err, ErrValidation) {
		t.Errorf("an event booked as an exam: %v", err)
	}
	if _, err := svc.Create(ctx, m, DomainEvents, exam("Quiz", c.hall, c.at(2, 9, 0), c.at(2, 10, 0), nil)); !errors.Is(err, ErrValidation) {
		t.Errorf("an exam booked as an event: %v", err)
	}
	if _, err := svc.CheckConflicts(ctx, m, DomainEvents, ConflictCheckRequest{ScheduleInput: exam("Quiz", c.hall, c.at(2, 9, 0), c.at(2, 10, 0), nil)}); !errors.Is(err, ErrValidation) {
		t.Errorf("an exam previewed as an event: %v", err)
	}
	// A test becomes an exam, never an event
	asTest := exam("Physics paper", c.room101, c.at(0, 9, 0), c.at(0, 10, 0), sections(c.sa))
	asTest.EventType = TypeTest
	if got, err := svc.Update(ctx, m, DomainExams, paper.ID, asTest); err != nil || got.EventType != TypeTest {
		t.Errorf("exam to test = %+v, %v", got, err)
	}
	asEvent := asTest
	asEvent.EventType = TypeEvent
	if _, err := svc.Update(ctx, m, DomainExams, paper.ID, asEvent); !errors.Is(err, ErrValidation) {
		t.Errorf("an exam turned into an event: %v", err)
	}

	// Boards, schedules and single bookings are the module's own
	for d, want := range map[Domain][]string{DomainExams: {"Physics paper"}, DomainEvents: {"Book fair"}} {
		page, err := svc.List(ctx, m, d, ScheduleFilter{})
		if err != nil || !slices.Equal(titles(page.Items), want) {
			t.Errorf("%s board = %v, %v", d, titles(page.Items), err)
		}
	}
	for _, x := range []struct {
		d  Domain
		id int64
	}{{DomainEvents, paper.ID}, {DomainExams, fair.ID}} {
		if _, err := svc.Get(ctx, m, x.d, x.id); !errors.Is(err, ErrNotFound) {
			t.Errorf("%s opened %d: %v", x.d, x.id, err)
		}
		if _, err := svc.Cancel(ctx, m, x.d, x.id, CancelInput{}); !errors.Is(err, ErrNotFound) {
			t.Errorf("%s cancelled %d: %v", x.d, x.id, err)
		}
		if _, err := svc.SetStatus(ctx, m, x.d, x.id, StatusInput{Status: StatusCompleted}); !errors.Is(err, ErrNotFound) {
			t.Errorf("%s completed %d: %v", x.d, x.id, err)
		}
		if err := svc.Delete(ctx, m, x.d, x.id); !errors.Is(err, ErrNotFound) {
			t.Errorf("%s deleted %d: %v", x.d, x.id, err)
		}
		if _, err := svc.CheckConflicts(ctx, m, x.d, ConflictCheckRequest{
			ScheduleInput:  exam("Probe", c.hall, c.at(3, 9, 0), c.at(3, 10, 0), nil),
			ExcludeEventID: &x.id,
		}); x.d == DomainExams && !errors.Is(err, ErrNotFound) {
			t.Errorf("exams previewed an edit of the event: %v", err)
		}
	}
	if _, err := svc.Update(ctx, m, DomainEvents, paper.ID, event("Hijack", c.room101, c.at(0, 9, 0), c.at(0, 10, 0))); !errors.Is(err, ErrNotFound) {
		t.Errorf("events edited an exam: %v", err)
	}

	// An exam coordinator without scheduling.*: exams in full, the venues to
	// pick from, events only as reserved slots
	coord := c.custom(c.teacherB, rbac.ExamsView, rbac.ExamsManage)
	if vs, err := svc.ListVenues(ctx, coord, DomainExams, VenueFilter{}); err != nil || len(vs) != 2 {
		t.Errorf("coordinator venues = %v, %v", vs, err)
	}
	if _, err := svc.ListVenues(ctx, coord, DomainEvents, VenueFilter{}); !errors.Is(err, ErrForbiddenScope) {
		t.Errorf("coordinator read venues as events: %v", err)
	}
	if _, err := svc.CreateVenue(ctx, coord, VenueInput{Name: "Shed", Capacity: 4}); !errors.Is(err, ErrForbiddenScope) {
		t.Errorf("coordinator created a venue: %v", err)
	}
	if _, err := svc.Create(ctx, coord, DomainEvents, event("Party", c.hall, c.at(4, 9, 0), c.at(4, 10, 0))); !errors.Is(err, ErrForbiddenScope) {
		t.Errorf("coordinator booked an event: %v", err)
	}
	avail, err := svc.Availability(ctx, coord, DomainExams, c.monday, c.monday.Add(24*time.Hour))
	if err != nil {
		t.Fatalf("coordinator availability: %v", err)
	}
	shown := map[string]bool{}
	for _, v := range avail.Venues {
		for _, b := range v.Bookings {
			shown[b.Title] = b.Redacted
		}
	}
	if redacted, ok := shown["Physics paper"]; !ok || redacted {
		t.Errorf("the exam is not shown in full: %v", shown)
	}
	if redacted, ok := shown[ReservedCampusEvent]; !ok || !redacted || len(shown) != 2 {
		t.Errorf("the event is not shown as reserved: %v", shown)
	}
	// Its conflicts with the event, previewed and refused, say no more
	clash := exam("Biology paper", c.room101, c.at(0, 11, 0), c.at(0, 11, 30), sections(c.sb))
	report, err := svc.CheckConflicts(ctx, coord, DomainExams, ConflictCheckRequest{ScheduleInput: clash})
	if err != nil || len(report.BlockingConflicts) != 1 {
		t.Fatalf("coordinator preview = %+v, %v", report, err)
	}
	got := report.BlockingConflicts[0]
	if got.Title != ReservedCampusEvent || !got.Redacted || strings.Contains(got.Message, "Book fair") || *got.EventID != fair.ID {
		t.Errorf("redacted conflict = %+v", got)
	}
	_, err = svc.Create(ctx, coord, DomainExams, clash)
	ce := conflictOf(t, err, "coordinator over the event")
	for _, it := range ce.Conflicts {
		if strings.Contains(it.Title+it.Message, "Book fair") {
			t.Errorf("a 409 leaked the event: %+v", it)
		}
	}
	// A manager browsing both is shown both
	report, err = svc.CheckConflicts(ctx, m, DomainExams, ConflictCheckRequest{ScheduleInput: clash})
	if err != nil || report.BlockingConflicts[0].Title != "Book fair" || report.BlockingConflicts[0].Redacted {
		t.Errorf("manager preview = %+v, %v", report, err)
	}

	// And the other way round: an events manager sees exams as reserved
	events := c.custom(c.teacherB, rbac.SchedulingView, rbac.SchedulingManage)
	avail, err = svc.Availability(ctx, events, DomainEvents, c.monday, c.monday.Add(24*time.Hour))
	if err != nil {
		t.Fatalf("events availability: %v", err)
	}
	titlesShown := []string{}
	for _, v := range avail.Venues {
		for _, b := range v.Bookings {
			titlesShown = append(titlesShown, b.Title)
		}
	}
	slices.Sort(titlesShown)
	if !slices.Equal(titlesShown, []string{"Book fair", ReservedExamination}) {
		t.Errorf("events manager availability = %v", titlesShown)
	}
	if _, err := svc.Availability(ctx, events, DomainExams, c.monday, c.monday.Add(24*time.Hour)); !errors.Is(err, ErrForbiddenScope) {
		t.Errorf("an events manager read hall availability as exams: %v", err)
	}
}

func TestDeleteBookings(t *testing.T) {
	owner, svc := setup(t)
	c := newCampus(t, owner)
	ctx := context.Background()
	m := c.manager()
	var withdrawn []int64
	svc.SetOnScheduleDeleted(func(_ context.Context, _ *db.Queries, inst int32, id int64) error {
		if inst != c.id {
			t.Errorf("hook told of institution %d", inst)
		}
		withdrawn = append(withdrawn, id)
		return nil
	})

	draftIn := exam("Draft paper", c.hall, c.at(0, 9, 0), c.at(0, 10, 0), sections(c.sa))
	draftIn.Status = StatusDraft
	draft := mustCreate(t, svc, m, draftIn)
	confirmed := mustCreate(t, svc, m, exam("Confirmed paper", c.room101, c.at(0, 9, 0), c.at(0, 10, 0), sections(c.sa)))
	called := mustCreate(t, svc, m, exam("Called off", c.room101, c.at(1, 9, 0), c.at(1, 10, 0), sections(c.sa)))
	if _, err := svc.Cancel(ctx, m, DomainExams, called.ID, CancelInput{}); err != nil {
		t.Fatalf("cancel: %v", err)
	}
	held := mustCreate(t, svc, m, exam("Held paper", c.room101,
		time.Now().Add(-3*time.Hour).In(ist).Format(time.RFC3339), time.Now().Add(-2*time.Hour).In(ist).Format(time.RFC3339), sections(c.sa)))
	if _, err := svc.SetStatus(ctx, m, DomainExams, held.ID, StatusInput{Status: StatusCompleted}); err != nil {
		t.Fatalf("complete: %v", err)
	}
	if got, _ := svc.Get(ctx, m, DomainExams, held.ID); got == nil || got.CanDelete || got.CanEdit {
		t.Errorf("a completed booking offers deletion: %+v", got)
	}
	if got, _ := svc.Get(ctx, m, DomainExams, called.ID); got == nil || !got.CanDelete || got.CanEdit {
		t.Errorf("a cancelled booking = %+v", got)
	}

	// A completed booking is the record of what was held
	if err := svc.Delete(ctx, m, DomainExams, held.ID); !errors.Is(err, ErrInvalidState) {
		t.Errorf("a completed booking was deleted: %v", err)
	}
	// Another institution reaches none of them
	other := newCampus(t, owner).manager()
	if err := svc.Delete(ctx, other, DomainExams, confirmed.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("another institution deleted a booking: %v", err)
	}
	// A failing hook takes the deletion back with it
	fail := errors.New("alert store down")
	svc.SetOnScheduleDeleted(func(context.Context, *db.Queries, int32, int64) error { return fail })
	if err := svc.Delete(ctx, m, DomainExams, confirmed.ID); !errors.Is(err, fail) {
		t.Errorf("delete with a failing hook = %v", err)
	}
	if _, err := svc.Get(ctx, m, DomainExams, confirmed.ID); err != nil {
		t.Errorf("a rolled-back deletion took the booking: %v", err)
	}
	svc.SetOnScheduleDeleted(func(_ context.Context, _ *db.Queries, _ int32, id int64) error {
		withdrawn = append(withdrawn, id)
		return nil
	})

	for _, b := range []ScheduledEventItem{draft, confirmed, called} {
		if err := svc.Delete(ctx, m, DomainExams, b.ID); err != nil {
			t.Fatalf("delete %q: %v", b.Title, err)
		}
		if _, err := svc.Get(ctx, m, DomainExams, b.ID); !errors.Is(err, ErrNotFound) {
			t.Errorf("%q is still there: %v", b.Title, err)
		}
	}
	if !slices.Equal(withdrawn, []int64{draft.ID, confirmed.ID, called.ID}) {
		t.Errorf("alerts withdrawn for %v", withdrawn)
	}
	if err := svc.Delete(ctx, m, DomainExams, confirmed.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("deleted twice: %v", err)
	}
	var targets int
	if err := owner.QueryRow(ctx, `SELECT COUNT(*) FROM scheduled_event_targets WHERE event_id = ANY ($1)`,
		[]int64{draft.ID, confirmed.ID, called.ID}).Scan(&targets); err != nil || targets != 0 {
		t.Errorf("selectors left behind: %d, %v", targets, err)
	}
	// The room it held is free at once
	mustCreate(t, svc, m, exam("Takes the freed room", c.room101, c.at(0, 9, 0), c.at(0, 10, 0), sections(c.sb)))

	// Each deletion is in the audit trail, with what was deleted
	var n int
	var prior string
	if err := owner.QueryRow(ctx, `
		SELECT COUNT(*), MIN(metadata->>'prior_status') FILTER (WHERE resource_id = $2)
		FROM audit_logs WHERE institution_id = $1 AND action = 'scheduling.event.deleted' AND severity = 'warning'`,
		c.id, strconv.FormatInt(confirmed.ID, 10)).Scan(&n, &prior); err != nil || n != 3 || prior != StatusScheduled {
		t.Errorf("audit trail: %d deletions, prior status %q, %v", n, prior, err)
	}

	// Teachers delete their own bookings only; another's draft is not even there
	a, b := c.teacher(c.teacherA), c.teacher(c.teacherB)
	own := mustCreate(t, svc, a, exam("10-A quiz", c.hall, c.at(2, 9, 0), c.at(2, 10, 0), sections(c.sa)))
	ownDraftIn := exam("10-A draft quiz", c.hall, c.at(2, 11, 0), c.at(2, 12, 0), sections(c.sa))
	ownDraftIn.Status = StatusDraft
	ownDraft := mustCreate(t, svc, a, ownDraftIn)
	if got, _ := svc.Get(ctx, b, DomainExams, own.ID); got == nil || got.CanDelete {
		t.Errorf("another teacher is offered deletion: %+v", got)
	}
	if err := svc.Delete(ctx, b, DomainExams, own.ID); !errors.Is(err, ErrForbiddenScope) {
		t.Errorf("another teacher deleted a booking: %v", err)
	}
	if err := svc.Delete(ctx, b, DomainExams, ownDraft.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("another teacher deleted a draft: %v", err)
	}
	if err := svc.Delete(ctx, c.student(c.stuA1User), DomainExams, own.ID); !errors.Is(err, ErrForbiddenScope) {
		t.Errorf("a student deleted an exam: %v", err)
	}
	if !own.CanDelete {
		t.Error("an author is not offered deletion")
	}
	if err := svc.Delete(ctx, a, DomainExams, own.ID); err != nil {
		t.Errorf("an author could not delete their booking: %v", err)
	}
}

func TestExamSummary(t *testing.T) {
	owner, svc := setup(t)
	c := newCampus(t, owner)
	ctx := context.Background()
	m := c.manager()
	// The clock stands at 08:00 on the campus's Monday (IST)
	now := c.monday.Add(8 * time.Hour)
	svc.now = func() time.Time { return now }
	const ist = 330

	held := mustCreate(t, svc, m, exam("Last week's paper", c.hall, c.at(-7, 9, 0), c.at(-7, 10, 0), sections(c.sa)))
	if _, err := svc.SetStatus(ctx, m, DomainExams, held.ID, StatusInput{Status: StatusCompleted}); err != nil {
		t.Fatalf("complete: %v", err)
	}
	mustCreate(t, svc, m, exam("Monday maths", c.hall, c.at(0, 9, 0), c.at(0, 10, 0), sections(c.sa)))
	mustCreate(t, svc, m, exam("Monday science", c.room101, c.at(0, 11, 0), c.at(0, 12, 0), sections(c.sb)))
	mustCreate(t, svc, m, exam("Thursday history", c.hall, c.at(3, 9, 0), c.at(3, 10, 0), sections(c.sa)))
	mustCreate(t, svc, m, exam("Next month's paper", c.hall, c.at(30, 9, 0), c.at(30, 10, 0), sections(c.sa)))
	called := mustCreate(t, svc, m, exam("Called off", c.hall, c.at(1, 9, 0), c.at(1, 10, 0), sections(c.sa)))
	if _, err := svc.Cancel(ctx, m, DomainExams, called.ID, CancelInput{}); err != nil {
		t.Fatalf("cancel: %v", err)
	}
	managerDraft := exam("Manager's draft", c.hall, c.at(5, 9, 0), c.at(5, 10, 0), sections(c.sa))
	managerDraft.Status = StatusDraft
	mustCreate(t, svc, m, managerDraft)
	teacherDraft := exam("Teacher's draft", c.room101, c.at(5, 9, 0), c.at(5, 10, 0), sections(c.sa))
	teacherDraft.Status = StatusDraft
	mustCreate(t, svc, c.teacher(c.teacherA), teacherDraft)
	// An event today counts for nothing here
	mustCreate(t, svc, m, event("Monday assembly", c.hall, c.at(0, 13, 0), c.at(0, 14, 0)))

	summary := func(actor Actor, f SummaryFilter) *ExamSummary {
		t.Helper()
		s, err := svc.ExamSummary(ctx, actor, f)
		if err != nil {
			t.Fatalf("summary of %d: %v", actor.UserID, err)
		}
		return s
	}
	board := summary(m, SummaryFilter{OffsetMinutes: ist})
	if board.RoleScope != SummaryBoard || board.UpcomingCount != 4 || board.TodayCount != 2 || board.HallsBookedToday != 2 ||
		board.ThisWeekCount != 3 || board.DraftCount != 2 || board.CompletedCount != 1 {
		t.Errorf("manager's board = %+v", board)
	}
	// A viewing teacher sees the board, but only its own drafts
	if s := summary(c.teacher(c.teacherB), SummaryFilter{OffsetMinutes: ist}); s.RoleScope != SummaryBoard || s.UpcomingCount != 4 || s.DraftCount != 0 {
		t.Errorf("teacher B's board = %+v", s)
	}
	if s := summary(c.teacher(c.teacherA), SummaryFilter{OffsetMinutes: ist}); s.DraftCount != 1 {
		t.Errorf("teacher A's drafts = %+v", s)
	}
	// Booking without viewing: the figures of its own bookings
	if s := summary(c.custom(c.teacherA, rbac.ExamsBook), SummaryFilter{OffsetMinutes: ist}); s.UpcomingCount != 0 || s.DraftCount != 1 {
		t.Errorf("a booker's own figures = %+v", s)
	}

	// Learners and guardians: their own, and their next exam
	stu := summary(c.student(c.stuA1User), SummaryFilter{OffsetMinutes: ist})
	if stu.RoleScope != SummarySelf || stu.UpcomingCount != 3 || stu.TodayCount != 1 || stu.ThisWeekCount != 2 ||
		stu.CompletedCount != 1 || stu.DraftCount != 0 || stu.HallsBookedToday != 0 {
		t.Errorf("10-A student = %+v", stu)
	}
	if stu.NextExam == nil || stu.NextExam.Title != "Monday maths" || stu.NextExam.CanEdit || stu.NextExam.CanDelete {
		t.Errorf("10-A student's next exam = %+v", stu.NextExam)
	}
	if s := summary(c.student(c.stuB1User), SummaryFilter{OffsetMinutes: ist}); s.UpcomingCount != 1 || s.NextExam == nil || s.NextExam.Title != "Monday science" {
		t.Errorf("10-B student = %+v", s)
	}
	if s := summary(c.student(c.stu9User), SummaryFilter{}); s.UpcomingCount != 0 || s.NextExam != nil {
		t.Errorf("9-A student = %+v", s)
	}
	both := summary(c.parent(c.parentMulti), SummaryFilter{OffsetMinutes: ist})
	if both.UpcomingCount != 4 || both.TodayCount != 2 {
		t.Errorf("parent of both = %+v", both)
	}
	ward := summary(c.parent(c.parentMulti), SummaryFilter{OffsetMinutes: ist, WardID: &c.stuB1})
	if ward.UpcomingCount != 1 || ward.NextExam == nil || ward.NextExam.Title != "Monday science" {
		t.Errorf("parent's 10-B ward = %+v", ward)
	}
	if _, err := svc.ExamSummary(ctx, c.parent(c.parentMulti), SummaryFilter{WardID: &c.stu9}); !errors.Is(err, ErrValidation) {
		t.Errorf("another child's summary: %v", err)
	}
	// The week is the board's "This week": seven local days from the start
	// of today, so next Monday's dawn paper, within seven days of now (08:00),
	// is upcoming but not this week's
	mustCreate(t, svc, m, exam("Next Monday's dawn paper", c.hall, c.at(7, 6, 0), c.at(7, 7, 0), sections(c.sa)))
	if s := summary(m, SummaryFilter{OffsetMinutes: ist}); s.UpcomingCount != 5 || s.ThisWeekCount != 3 {
		t.Errorf("manager's board with next Monday's paper = %+v", s)
	}
	if s := summary(c.student(c.stuA1User), SummaryFilter{OffsetMinutes: ist}); s.UpcomingCount != 4 || s.ThisWeekCount != 2 {
		t.Errorf("10-A student with next Monday's paper = %+v", s)
	}
	// Under way is still next
	now = c.monday.Add(9*time.Hour + 30*time.Minute)
	if s := summary(c.student(c.stuA1User), SummaryFilter{OffsetMinutes: ist}); s.NextExam == nil || s.NextExam.Title != "Monday maths" {
		t.Errorf("an exam under way is not next: %+v", s.NextExam)
	}

	if _, err := svc.ExamSummary(ctx, c.custom(c.teacherA, rbac.SchedulingSelf, rbac.SchedulingManage), SummaryFilter{}); !errors.Is(err, ErrForbiddenScope) {
		t.Errorf("scheduling.* read the exam summary: %v", err)
	}
	if _, err := svc.ExamSummary(ctx, m, SummaryFilter{OffsetMinutes: 841}); !errors.Is(err, ErrValidation) {
		t.Errorf("an offset beyond UTC+14 was accepted: %v", err)
	}
}

// Previewing an edit of another account's booking: their draft is not even
// there (as reading, changing or deleting it), their confirmed one refused
func TestConflictPreviewHidesAnothersDraft(t *testing.T) {
	owner, svc := setup(t)
	c := newCampus(t, owner)
	ctx := context.Background()
	a, b := c.teacher(c.teacherA), c.teacher(c.teacherB)
	draftIn := exam("Unannounced", c.hall, c.at(2, 9, 0), c.at(2, 10, 0), sections(c.sa))
	draftIn.Status = StatusDraft
	draft := mustCreate(t, svc, a, draftIn)
	confirmed := mustCreate(t, svc, a, exam("Announced", c.room101, c.at(2, 11, 0), c.at(2, 12, 0), sections(c.sa)))

	// Teacher B previews a booking of its own section, excluding A's
	preview := func(id int64) error {
		t.Helper()
		_, err := svc.CheckConflicts(ctx, b, DomainExams, ConflictCheckRequest{
			ScheduleInput:  exam("Mine now", c.room101, c.at(3, 9, 0), c.at(3, 10, 0), sections(c.sb)),
			ExcludeEventID: &id,
		})
		return err
	}
	if err := preview(draft.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("another's draft in a preview: %v, want ErrNotFound", err)
	}
	// Exactly as a booking that does not exist
	if err := preview(1 << 62); !errors.Is(err, ErrNotFound) {
		t.Errorf("no such booking in a preview: %v, want ErrNotFound", err)
	}
	if err := preview(confirmed.ID); !errors.Is(err, ErrForbiddenScope) {
		t.Errorf("another's confirmed booking in a preview: %v, want ErrForbiddenScope", err)
	}
	// The author, and a manager, preview edits of the draft
	for _, who := range []Actor{a, c.manager()} {
		if _, err := svc.CheckConflicts(ctx, who, DomainExams, ConflictCheckRequest{ScheduleInput: draftIn, ExcludeEventID: &draft.ID}); err != nil {
			t.Errorf("%d previews an edit of the draft: %v", who.UserID, err)
		}
	}
}

// An exam's assessment may be picked before its course: without one, the
// options are the assessments of every active course, each naming its
// course, grade and section, and a teacher's are those they set or teach
func TestLinkableAssessmentsWithoutACourse(t *testing.T) {
	owner, svc := setup(t)
	c := newCampus(t, owner)
	ctx := context.Background()
	var science, latin int32
	for _, x := range []struct {
		dest               *int32
		name, code, status string
	}{{&science, "Science", "SCI", "active"}, {&latin, "Latin", "LAT", "archived"}} {
		if err := owner.QueryRow(ctx, `INSERT INTO courses (institution_id, name, code, status) VALUES ($1, $2, $3, $4) RETURNING id`,
			c.id, x.name, x.code, x.status).Scan(x.dest); err != nil {
			t.Fatalf("course %s: %v", x.name, err)
		}
	}
	// Assessments go before their authors (RESTRICT)
	t.Cleanup(func() {
		if _, err := owner.Exec(context.Background(), "DELETE FROM assessments WHERE institution_id = $1", c.id); err != nil {
			t.Errorf("cleanup assessments: %v", err)
		}
	})
	assessment := func(title string, course int32, section *int64, by int64) int64 {
		t.Helper()
		var id int64
		if err := owner.QueryRow(ctx, `
			INSERT INTO assessments (institution_id, academic_term_id, grade_id, section_id, course_id, title, assessment_date, created_by_user_id)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8) RETURNING id`,
			c.id, c.term, c.g10, section, course, title, c.monday.Format(time.DateOnly), by).Scan(&id); err != nil {
			t.Fatalf("assessment %s: %v", title, err)
		}
		return id
	}
	algebra := assessment("Algebra mid-term", c.math, &c.sa, c.admin) // 10-A, taught by A
	physics := assessment("Physics quiz", science, &c.sb, c.admin)    // 10-B, taught by B
	final := assessment("Grade 10 final", c.math, nil, c.teacherA)    // grade-wide, set by A
	grammar := assessment("Latin grammar", latin, &c.sa, c.admin)     // an archived course's

	options := func(actor Actor, d Domain, course *int32) map[int64]TargetOption {
		t.Helper()
		resp, err := svc.TargetOptions(ctx, actor, d, "", course)
		if err != nil {
			t.Fatalf("options of %d: %v", actor.UserID, err)
		}
		out := map[int64]TargetOption{}
		for _, o := range resp.Assessments {
			out[o.ID] = o
		}
		return out
	}
	ids := func(m map[int64]TargetOption) []int64 {
		out := []int64{}
		for id := range m {
			out = append(out, id)
		}
		slices.Sort(out)
		return out
	}
	sorted := func(v ...int64) []int64 { slices.Sort(v); return v }

	all := options(c.manager(), DomainExams, nil)
	if got := ids(all); !slices.Equal(got, sorted(algebra, physics, final)) {
		t.Errorf("a manager's assessments without a course = %v", got)
	}
	if o := all[algebra]; o.CourseID == nil || *o.CourseID != c.math || o.GradeID == nil || *o.GradeID != c.g10 ||
		o.SectionID == nil || *o.SectionID != c.sa || !strings.HasPrefix(o.Detail, "Mathematics · Grade 10-A") {
		t.Errorf("a section's assessment = %+v", o)
	}
	if o := all[final]; o.CourseID == nil || *o.CourseID != c.math || o.SectionID != nil || !strings.HasPrefix(o.Detail, "Mathematics · Grade 10") {
		t.Errorf("a grade-wide assessment = %+v", o)
	}
	if got := ids(options(c.teacher(c.teacherA), DomainExams, nil)); !slices.Equal(got, sorted(algebra, final)) {
		t.Errorf("teacher A's assessments without a course = %v", got)
	}
	if got := ids(options(c.teacher(c.teacherB), DomainExams, nil)); !slices.Equal(got, []int64{physics}) {
		t.Errorf("teacher B's assessments without a course = %v", got)
	}
	// A course's, as before (an archived one a booking keeps included)
	byCourse := options(c.manager(), DomainExams, &science)
	if got := ids(byCourse); !slices.Equal(got, []int64{physics}) || strings.HasPrefix(byCourse[physics].Detail, "Science") {
		t.Errorf("Science's assessments = %v (%+v)", got, byCourse[physics])
	}
	if got := ids(options(c.manager(), DomainExams, &latin)); !slices.Equal(got, []int64{grammar}) {
		t.Errorf("Latin's assessments = %v", got)
	}
	// Events list none without a course
	if got := ids(options(c.manager(), DomainEvents, nil)); len(got) != 0 {
		t.Errorf("events' assessments without a course = %v", got)
	}
}
