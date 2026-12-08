package scheduling

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/RahulKeyath/class-room-management-system/backend/internal/rbac"
)

// The account's own schedule and the visibility check of one booking each
// carry a copy of who a booking concerns, and every list a copy of a
// booking's columns (sqlc queries cannot share SQL). The copies must never
// drift apart, or a booking listed on a schedule could be refused on opening.
func TestSharedScheduleSQLBlocksAreIdentical(t *testing.T) {
	raw, err := os.ReadFile("../../sql/queries/scheduling.sql")
	if err != nil {
		t.Fatalf("read queries: %v", err)
	}
	src := string(raw)
	copies := map[string]int{
		// ListMyScheduledEventsCursor, CheckScheduledEventVisible
		"schedule_actor_scope": 2,
		"schedule_candidates":  2,
		"schedule_eligibility": 2,
		// GetScheduledEventByID, ListScheduledEventsCursor, ListMyScheduledEventsCursor
		"schedule_event_columns": 3,
	}
	for _, m := range regexp.MustCompile(`-- shared:(\w+):begin`).FindAllStringSubmatch(src, -1) {
		if _, ok := copies[m[1]]; !ok {
			t.Errorf("shared block %q is not checked", m[1])
		}
	}
	normalize := func(s string) string {
		lines := strings.Split(strings.TrimSpace(s), "\n")
		for i, l := range lines {
			lines[i] = strings.TrimSpace(l)
		}
		return strings.Join(lines, "\n")
	}
	for name, want := range copies {
		re := regexp.MustCompile(`(?s)-- shared:` + name + `:begin\n(.*?)-- shared:` + name + `:end`)
		found := re.FindAllStringSubmatch(src, -1)
		if len(found) != want {
			t.Errorf("%s: %d copies, want %d", name, len(found), want)
			continue
		}
		first := normalize(found[0][1])
		if first == "" {
			t.Errorf("%s: empty block", name)
		}
		for i, f := range found[1:] {
			if normalize(f[1]) != first {
				t.Errorf("%s: copy %d differs from the first", name, i+2)
			}
		}
	}
	// Drafts are never on anyone's schedule
	re := regexp.MustCompile(`(?s)-- shared:schedule_eligibility:begin\n(.*?)-- shared:schedule_eligibility:end`)
	if block := re.FindStringSubmatch(src); block == nil || !strings.Contains(block[1], "e.status <> 'draft'") {
		t.Error("the eligibility block lets drafts through")
	}
}

func input(audience string, targets ...TargetRef) ScheduleInput {
	return ScheduleInput{
		EventType: TypeExam, Title: "Algebra mid-term", VenueID: 4,
		StartsAt: "2026-12-07T09:00:00.1234+05:30", EndsAt: "2026-12-07T11:00:00+05:30",
		AudienceType: audience, Targets: targets,
	}
}

func TestNormalizeSchedule(t *testing.T) {
	in := input(AudienceSections, TargetRef{Type: TargetSection, ID: 9}, TargetRef{Type: TargetSection, ID: 4}, TargetRef{Type: TargetSection, ID: 9})
	in.Title = "  Algebra mid-term  "
	b, err := normalizeSchedule(in)
	if err != nil {
		t.Fatalf("valid booking refused: %v", err)
	}
	if b.title != "Algebra mid-term" || b.status != StatusScheduled || b.recipients != RecipientsStudentsAndParents || !b.notify {
		t.Errorf("defaults = %+v", b)
	}
	// Stored in UTC, to the millisecond; the author's local day kept apart
	if want := time.Date(2026, 12, 7, 3, 30, 0, 123_000_000, time.UTC); !b.startsAt.Equal(want) || b.startsAt.Location() != time.UTC {
		t.Errorf("starts_at = %v, want %v", b.startsAt, want)
	}
	if b.offsetMinutes != 330 || b.localStart.Format("Mon 15:04") != "Mon 09:00" || isoWeekday(b.localStart) != 1 {
		t.Errorf("local start = %v (offset %d)", b.localStart, b.offsetMinutes)
	}
	if len(b.targets) != 2 || b.targets[0].ID != 4 || b.targets[1].ID != 9 {
		t.Errorf("targets not deduplicated and sorted: %+v", b.targets)
	}
	off := false
	in.NotifyRecipients = &off
	if b, _ := normalizeSchedule(in); b.notify {
		t.Error("notify_recipients false was ignored")
	}

	// Exactly 14 days is allowed, a millisecond more is not
	long := input(AudienceSchool)
	long.StartsAt, long.EndsAt = "2026-12-01T00:00:00Z", "2026-12-15T00:00:00Z"
	if _, err := normalizeSchedule(long); err != nil {
		t.Errorf("a 14-day booking refused: %v", err)
	}

	cases := map[string]func(*ScheduleInput){
		"unknown type":          func(in *ScheduleInput) { in.EventType = "party" },
		"empty title":           func(in *ScheduleInput) { in.Title = "  " },
		"multi-line title":      func(in *ScheduleInput) { in.Title = "a\nb" },
		"long title":            func(in *ScheduleInput) { in.Title = strings.Repeat("x", MaxTitleLen+1) },
		"no venue":              func(in *ScheduleInput) { in.VenueID = 0 },
		"no offset":             func(in *ScheduleInput) { in.StartsAt = "2026-12-07T09:00:00" },
		"a date alone":          func(in *ScheduleInput) { in.EndsAt = "2026-12-07" },
		"ends before it starts": func(in *ScheduleInput) { in.EndsAt = "2026-12-07T08:00:00+05:30" },
		"ends as it starts":     func(in *ScheduleInput) { in.EndsAt = in.StartsAt },
		"longer than 14 days":   func(in *ScheduleInput) { in.EndsAt = "2026-12-21T09:00:00.1244+05:30" },
		"cancelled on creation": func(in *ScheduleInput) { in.Status = StatusCancelled },
		"unknown audience":      func(in *ScheduleInput) { in.AudienceType = "planet" },
		"grade's recipients all": func(in *ScheduleInput) {
			in.AudienceType, in.RecipientGroup, in.Targets = AudienceGrades, RecipientsAll, []TargetRef{{Type: TargetGrade, ID: 1}}
		},
		"school with targets": func(in *ScheduleInput) {
			in.AudienceType, in.Targets = AudienceSchool, []TargetRef{{Type: TargetGrade, ID: 1}}
		},
		"sections naming a grade": func(in *ScheduleInput) {
			in.AudienceType, in.Targets = AudienceSections, []TargetRef{{Type: TargetGrade, ID: 1}}
		},
		"no targets":       func(in *ScheduleInput) { in.AudienceType, in.Targets = AudienceSections, nil },
		"zero target":      func(in *ScheduleInput) { in.Targets = []TargetRef{{Type: TargetSection, ID: 0}} },
		"negative course":  func(in *ScheduleInput) { c := int32(-1); in.CourseID = &c },
		"zero supervisor":  func(in *ScheduleInput) { s := int64(0); in.SupervisorUserID = &s },
		"seconds offset":   func(in *ScheduleInput) { in.StartsAt = "2026-12-07T09:00:00+05:30:10" },
		"offset past 14 h": func(in *ScheduleInput) { in.StartsAt = "2026-12-07T09:00:00+15:00" },
	}
	for name, mutate := range cases {
		in := input(AudienceSections, TargetRef{Type: TargetSection, ID: 1})
		mutate(&in)
		if _, err := normalizeSchedule(in); !errors.Is(err, ErrValidation) {
			t.Errorf("%s: err = %v, want ErrValidation", name, err)
		}
	}
	many := make([]TargetRef, MaxTargets+1)
	for i := range many {
		many[i] = TargetRef{Type: TargetStudent, ID: int64(i + 1)}
	}
	if _, err := normalizeSchedule(input(AudienceIndividuals, many...)); !errors.Is(err, ErrValidation) {
		t.Errorf("too many targets: %v", err)
	}
}

func TestNormalizeVenueCode(t *testing.T) {
	ok := map[[2]string]string{
		{" room  101 ", ""}:           "ROOM 101",
		{"", "Lab #2 (East wing)"}:    "LAB #2 EAST WING",
		{"exam-hall", "Main Hall"}:    "EXAM-HALL",
		{"", strings.Repeat("a", 60)}: strings.Repeat("A", 50),
	}
	for in, want := range ok {
		got, err := NormalizeVenueCode(in[0], in[1])
		if err != nil || got != want {
			t.Errorf("NormalizeVenueCode(%q, %q) = %q, %v; want %q", in[0], in[1], got, err, want)
		}
	}
	for _, bad := range [][2]string{{"", "()!"}, {"R@1", "Room"}, {strings.Repeat("A", 51), "Room"}} {
		if _, err := NormalizeVenueCode(bad[0], bad[1]); !errors.Is(err, ErrValidation) {
			t.Errorf("NormalizeVenueCode(%q, %q) accepted", bad[0], bad[1])
		}
	}
	v, err := normalizeVenue(VenueInput{Name: "  Science Lab ", Capacity: 30})
	if err != nil || v.Code != "SCIENCE LAB" || v.VenueType != VenueClassroom || v.Name != "Science Lab" {
		t.Errorf("normalizeVenue = %+v, %v", v, err)
	}
	for _, in := range []VenueInput{
		{Name: "Hall", Capacity: 0},
		{Name: "Hall", Capacity: maxVenueCapacity + 1},
		{Name: "Hall", Capacity: 10, VenueType: "spaceship"},
		{Name: "", Capacity: 10},
	} {
		if _, err := normalizeVenue(in); !errors.Is(err, ErrValidation) {
			t.Errorf("normalizeVenue(%+v) accepted", in)
		}
	}
}

func actorWith(user int64, perms ...rbac.Permission) Actor {
	return Actor{InstitutionID: 1, UserID: user, Permissions: rbac.Of(perms...)}
}

func TestCheckBookerScope(t *testing.T) {
	manager := actorWith(1, rbac.SchedulingManage)
	teacher := actorWith(2, rbac.SchedulingBook, rbac.SchedulingView)
	viewer := actorWith(3, rbac.SchedulingView, rbac.SchedulingSelf)
	other := int64(99)
	self := int64(2)
	sections := booking{audience: AudienceSections, targets: []TargetRef{{Type: TargetSection, ID: 1}}}
	pupils := booking{audience: AudienceIndividuals, targets: []TargetRef{{Type: TargetStudent, ID: 1}}}

	for _, b := range []booking{
		{audience: AudienceSchool},
		{audience: AudienceGrades, targets: []TargetRef{{Type: TargetGrade, ID: 1}}},
		{audience: AudienceRoles, targets: []TargetRef{{Type: TargetRole, ID: 1}}},
		{audience: AudienceIndividuals, targets: []TargetRef{{Type: TargetUser, ID: 1}}},
		{audience: AudienceSections, targets: sections.targets, supervisorID: &other},
	} {
		if err := checkBookerScope(manager, b, nullInt8); err != nil {
			t.Errorf("manager refused %+v: %v", b, err)
		}
		if err := checkBookerScope(teacher, b, nullInt8); !errors.Is(err, ErrForbiddenScope) {
			t.Errorf("teacher allowed %+v: %v", b, err)
		}
	}
	for _, b := range []booking{sections, pupils, {audience: AudienceSections, targets: sections.targets, supervisorID: &self}} {
		if err := checkBookerScope(teacher, b, nullInt8); err != nil {
			t.Errorf("teacher refused %+v: %v", b, err)
		}
	}
	// A supervisor a manager assigned stays when the author edits
	kept := booking{audience: AudienceSections, targets: sections.targets, supervisorID: &other}
	if err := checkBookerScope(teacher, kept, pgtype.Int8{Int64: other, Valid: true}); err != nil {
		t.Errorf("kept supervisor refused: %v", err)
	}
	if err := checkBookerScope(viewer, sections, nullInt8); !errors.Is(err, ErrForbiddenScope) {
		t.Errorf("a viewer may book: %v", err)
	}
}

func TestMayChange(t *testing.T) {
	author := pgtype.Int8{Int64: 2, Valid: true}
	if !mayChange(actorWith(1, rbac.SchedulingManage), author) {
		t.Error("a manager may not change another's booking")
	}
	if !mayChange(actorWith(2, rbac.SchedulingBook), author) {
		t.Error("an author may not change their own booking")
	}
	if mayChange(actorWith(3, rbac.SchedulingBook), author) || mayChange(actorWith(2, rbac.SchedulingView), author) {
		t.Error("another booker, or a viewer, may change it")
	}
	if mayChange(actorWith(2, rbac.SchedulingBook), pgtype.Int8{}) {
		t.Error("a booking whose author is gone is anyone's")
	}
}

func TestReachOf(t *testing.T) {
	if r := reachOf(booking{audience: AudienceSchool, recipients: RecipientsAll}); !r.allUsers || r.school {
		t.Errorf("school, everyone: %+v", r)
	}
	if r := reachOf(booking{audience: AudienceSchool, recipients: RecipientsStudents}); !r.school || !r.learners() {
		t.Errorf("school, students: %+v", r)
	}
	// Parents alone bring no students into the room
	if r := reachOf(booking{audience: AudienceSections, recipients: RecipientsParents,
		targets: []TargetRef{{Type: TargetSection, ID: 1}}}); r.learners() {
		t.Errorf("parents only: %+v", r)
	}
	r := reachOf(booking{audience: AudienceIndividuals, recipients: RecipientsAll,
		targets: []TargetRef{{Type: TargetStudent, ID: 5}, {Type: TargetUser, ID: 6}}})
	if len(r.students) != 1 || len(r.users) != 1 || r.school {
		t.Errorf("individuals: %+v", r)
	}
}

func TestClockAndZones(t *testing.T) {
	if got := offsetLabel(330); got != "UTC+05:30" {
		t.Errorf("offsetLabel(330) = %s", got)
	}
	if got := offsetLabel(-240); got != "UTC-04:00" {
		t.Errorf("offsetLabel(-240) = %s", got)
	}
	if got := formatClock(clockOf(time.Date(2026, 1, 1, 14, 5, 59, 0, time.UTC))); got != "14:05" {
		t.Errorf("clock = %s", got)
	}
	if isoWeekday(time.Date(2026, 12, 6, 0, 0, 0, 0, time.UTC)) != 7 { // a Sunday
		t.Error("Sunday is not day 7")
	}
	b := booking{
		localStart: time.Date(2026, 12, 7, 9, 0, 0, 0, zoneOf(330)), localEnd: time.Date(2026, 12, 7, 11, 0, 0, 0, zoneOf(330)),
		offsetMinutes: 330,
	}
	if got := whenOf(b); got != "Mon 7 Dec 2026, 09:00–11:00 UTC+05:30" {
		t.Errorf("whenOf = %q", got)
	}
}

func TestWriteServiceError(t *testing.T) {
	id := int64(7)
	cases := []struct {
		err  error
		want int
	}{
		{&ConflictError{Message: "the venue is already booked at that time", Conflicts: []ConflictItem{{Kind: ConflictVenue, Blocking: true, EventID: &id}}}, http.StatusConflict},
		{ErrNotFound, http.StatusNotFound},
		{forbidden("no"), http.StatusForbidden},
		{invalid("bad"), http.StatusBadRequest},
		{badRef("gone"), http.StatusBadRequest},
		{fmt.Errorf("%w: done", ErrInvalidState), http.StatusConflict},
		{fmt.Errorf("%w: off", ErrVenueInactive), http.StatusConflict},
		{fmt.Errorf("%w: busy", ErrVenueInUse), http.StatusConflict},
		{fmt.Errorf("%w: X", ErrDuplicateVenue), http.StatusConflict},
		{errors.New("pq: relation does not exist"), http.StatusInternalServerError},
	}
	for _, c := range cases {
		rec := httptest.NewRecorder()
		writeServiceError(rec, httptest.NewRequest(http.MethodPost, "/", nil), c.err, "failed")
		if rec.Code != c.want {
			t.Errorf("%v: status %d, want %d", c.err, rec.Code, c.want)
		}
		if c.want == http.StatusInternalServerError && strings.Contains(rec.Body.String(), "relation") {
			t.Errorf("a database error leaked: %s", rec.Body)
		}
	}
	// A double booking answers with what it ran into
	rec := httptest.NewRecorder()
	writeServiceError(rec, httptest.NewRequest(http.MethodPost, "/", nil), cases[0].err, "failed")
	var body ConflictResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil || body.Error == "" || len(body.Conflicts) != 1 ||
		body.Conflicts[0].Kind != ConflictVenue || *body.Conflicts[0].EventID != 7 {
		t.Errorf("conflict body = %s (%v)", rec.Body, err)
	}
	if !errors.Is(cases[0].err, ErrConflict) {
		t.Error("a ConflictError is not ErrConflict")
	}
}
