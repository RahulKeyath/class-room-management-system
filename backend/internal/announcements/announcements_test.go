package announcements

import (
	"errors"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/RahulKeyath/class-room-management-system/backend/internal/rbac"
)

// The two feeds, the bell and the receipt check each carry a copy of who an
// announcement reaches (sqlc queries cannot share SQL). The copies must
// never drift apart, or the bell would count what the feed does not show.
func TestSharedSQLBlocksAreIdentical(t *testing.T) {
	raw, err := os.ReadFile("../../sql/queries/announcements.sql")
	if err != nil {
		t.Fatalf("read queries: %v", err)
	}
	src := string(raw)
	copies := map[string]int{
		// ListMyNotificationsCursor, ListMyRecentNotificationsCursor,
		// CountUnreadNotifications, CheckNotificationVisible
		"actor_scope": 4,
		"eligibility": 4,
		// Both feeds, and the bell's unread candidates
		"selectors": 3,
		// Both feeds
		"candidates": 2,
		"feed":       2,
	}
	// Every shared block is checked here
	for _, m := range regexp.MustCompile(`-- shared:(\w+):begin`).FindAllStringSubmatch(src, -1) {
		if _, ok := copies[m[1]]; !ok {
			t.Errorf("shared block %q is not checked", m[1])
		}
	}
	// Indentation differs with nesting; the SQL may not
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
}

func input(audience string, targets ...TargetRef) AnnouncementInput {
	return AnnouncementInput{Title: "Sports day", Body: "Friday, on the main field.", AudienceType: audience, Targets: targets}
}

func TestNormalize(t *testing.T) {
	now := time.Date(2026, 12, 1, 9, 0, 0, 123456789, time.UTC)
	in := input(AudienceSections, TargetRef{Type: TargetSection, ID: 9}, TargetRef{Type: TargetSection, ID: 4}, TargetRef{Type: TargetSection, ID: 9})
	in.Title = "  Sports day  "
	d, err := normalize(in, now, nil)
	if err != nil {
		t.Fatalf("valid announcement refused: %v", err)
	}
	if d.title != "Sports day" || d.category != CategoryGeneral || d.priority != PriorityNormal || d.status != StatusPublished {
		t.Errorf("defaults = %+v", d)
	}
	if d.recipients != RecipientsStudentsAndParents {
		t.Errorf("a section's default recipients = %s", d.recipients)
	}
	if len(d.targets) != 2 || d.targets[0].ID != 4 || d.targets[1].ID != 9 {
		t.Errorf("targets not deduplicated and sorted: %+v", d.targets)
	}
	// Published now, to the millisecond
	if !d.publishAt.Equal(now.Truncate(time.Millisecond)) {
		t.Errorf("publish_at = %v", d.publishAt)
	}
	// A role announcement reaches the accounts holding it
	if d, _ := normalize(input(AudienceRoles, TargetRef{Type: TargetRole, ID: 1}), now, nil); d.recipients != RecipientsAll {
		t.Errorf("a role's default recipients = %s", d.recipients)
	}

	// A backdated publish goes live now; a scheduled one keeps its time
	past, future := now.Add(-time.Hour), now.Add(48*time.Hour)
	in = input(AudienceSchool)
	in.PublishAt = &past
	if d, _ := normalize(in, now, nil); !d.publishAt.Equal(now.Truncate(time.Millisecond)) {
		t.Errorf("backdated publish_at = %v", d.publishAt)
	}
	in.PublishAt = &future
	if d, _ := normalize(in, now, nil); !d.publishAt.Equal(future.Truncate(time.Millisecond)) {
		t.Errorf("scheduled publish_at = %v", d.publishAt)
	}
	// A live announcement keeps its publish time whatever is asked
	fixed := now.Add(-24 * time.Hour)
	if d, _ := normalize(in, now, &fixed); !d.publishAt.Equal(fixed.Truncate(time.Millisecond)) {
		t.Errorf("fixed publish_at = %v", d.publishAt)
	}

	many := make([]TargetRef, MaxTargets+1)
	for i := range many {
		many[i] = TargetRef{Type: TargetStudent, ID: int64(i + 1)}
	}
	tooFar := now.Add(400 * 24 * time.Hour)
	expiresBefore := now.Add(-time.Minute)
	for name, bad := range map[string]func(*AnnouncementInput){
		"no title":         func(in *AnnouncementInput) { in.Title = "  " },
		"long title":       func(in *AnnouncementInput) { in.Title = strings.Repeat("é", MaxTitleLen+1) },
		"two-line title":   func(in *AnnouncementInput) { in.Title = "Line one\nline two" },
		"no body":          func(in *AnnouncementInput) { in.Body = "" },
		"long body":        func(in *AnnouncementInput) { in.Body = strings.Repeat("x", MaxBodyLen+1) },
		"NUL in body":      func(in *AnnouncementInput) { in.Body = "a\x00b" },
		"unknown category": func(in *AnnouncementInput) { in.Category = "gossip" },
		"unknown priority": func(in *AnnouncementInput) { in.Priority = "max" },
		"unknown audience": func(in *AnnouncementInput) { in.AudienceType = "galaxy" },
		"grades reaching all": func(in *AnnouncementInput) {
			*in = input(AudienceGrades, TargetRef{Type: TargetGrade, ID: 1})
			in.RecipientGroup = RecipientsAll
		},
		"sections reaching all": func(in *AnnouncementInput) {
			*in = input(AudienceSections, TargetRef{Type: TargetSection, ID: 1})
			in.RecipientGroup = RecipientsAll
		},
		"roles reaching students": func(in *AnnouncementInput) {
			*in = input(AudienceRoles, TargetRef{Type: TargetRole, ID: 1})
			in.RecipientGroup = RecipientsStudents
		},
		"school with targets": func(in *AnnouncementInput) { in.Targets = []TargetRef{{Type: TargetGrade, ID: 1}} },
		"no targets":          func(in *AnnouncementInput) { *in = input(AudienceGrades) },
		"wrong target type":   func(in *AnnouncementInput) { *in = input(AudienceGrades, TargetRef{Type: TargetSection, ID: 1}) },
		"zero id":             func(in *AnnouncementInput) { *in = input(AudienceSections, TargetRef{Type: TargetSection, ID: 0}) },
		"too many targets":    func(in *AnnouncementInput) { *in = input(AudienceIndividuals, many...) },
		"unknown status":      func(in *AnnouncementInput) { in.Status = "archived" },
		"scheduled too far":   func(in *AnnouncementInput) { in.PublishAt = &tooFar },
		"expired already":     func(in *AnnouncementInput) { in.ExpiresAt = &expiresBefore },
		"expires before publish": func(in *AnnouncementInput) {
			in.PublishAt = &future
			later := now.Add(time.Hour)
			in.ExpiresAt = &later
		},
	} {
		in := input(AudienceSchool)
		bad(&in)
		if _, err := normalize(in, now, nil); !errors.Is(err, ErrValidation) {
			t.Errorf("%s: err = %v, want a validation error", name, err)
		}
	}
}

func TestCheckSenderScope(t *testing.T) {
	sender := Actor{InstitutionID: 1, UserID: 7, Permissions: rbac.Of(rbac.AnnouncementsSend)}
	manager := Actor{InstitutionID: 1, UserID: 8, Permissions: rbac.Of(rbac.AnnouncementsManage)}
	reader := Actor{InstitutionID: 1, UserID: 9, Permissions: rbac.Of(rbac.AnnouncementsRead)}
	section := draft{audience: AudienceSections, targets: []TargetRef{{Type: TargetSection, ID: 1}}}
	student := draft{audience: AudienceIndividuals, targets: []TargetRef{{Type: TargetStudent, ID: 1}}}

	for name, d := range map[string]draft{"sections": section, "students": student} {
		if err := checkSenderScope(sender, d); err != nil {
			t.Errorf("sender to %s refused: %v", name, err)
		}
	}
	pinned := section
	pinned.pinned = true
	for name, d := range map[string]draft{
		"school":   {audience: AudienceSchool},
		"roles":    {audience: AudienceRoles, targets: []TargetRef{{Type: TargetRole, ID: 1}}},
		"grades":   {audience: AudienceGrades, targets: []TargetRef{{Type: TargetGrade, ID: 1}}},
		"accounts": {audience: AudienceIndividuals, targets: []TargetRef{{Type: TargetStudent, ID: 1}, {Type: TargetUser, ID: 2}}},
		"pinned":   pinned,
	} {
		if err := checkSenderScope(sender, d); !errors.Is(err, ErrForbiddenScope) {
			t.Errorf("sender to %s: err = %v, want out of scope", name, err)
		}
		if err := checkSenderScope(manager, d); err != nil {
			t.Errorf("manager to %s refused: %v", name, err)
		}
	}
	if err := checkSenderScope(reader, section); !errors.Is(err, ErrForbiddenScope) {
		t.Errorf("a reader may send: %v", err)
	}

	// Who may change a broadcast: its author, or a manager
	mine := pgtype.Int8{Int64: 7, Valid: true}
	theirs := pgtype.Int8{Int64: 99, Valid: true}
	if !mayChange(sender, mine) || mayChange(sender, theirs) || mayChange(sender, pgtype.Int8{}) {
		t.Error("a sender may change only their own")
	}
	if !mayChange(manager, theirs) || !mayChange(manager, pgtype.Int8{}) {
		t.Error("a manager may change anyone's")
	}
	if mayChange(Actor{UserID: 7, Permissions: rbac.Of(rbac.AnnouncementsRead)}, mine) {
		t.Error("an author without send may still change it")
	}
}

func TestStateOf(t *testing.T) {
	now := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	at := func(d time.Duration) pgtype.Timestamptz { return pgtype.Timestamptz{Time: now.Add(d), Valid: true} }
	for _, c := range []struct {
		status           string
		publish, expires pgtype.Timestamptz
		want             string
	}{
		{StatusDraft, at(-time.Hour), pgtype.Timestamptz{}, StateDraft},
		{StatusArchived, at(-time.Hour), pgtype.Timestamptz{}, StateArchived},
		{StatusPublished, at(time.Hour), pgtype.Timestamptz{}, StateScheduled},
		{StatusPublished, at(-time.Hour), at(-time.Minute), StateExpired},
		{StatusPublished, at(-time.Hour), at(time.Hour), StatePublished},
		{StatusPublished, at(0), pgtype.Timestamptz{}, StatePublished},
	} {
		if got := stateOf(c.status, c.publish, c.expires, now); got != c.want {
			t.Errorf("stateOf(%s, %v, %v) = %s, want %s", c.status, c.publish.Time, c.expires.Time, got, c.want)
		}
	}
}

func TestCursors(t *testing.T) {
	for _, c := range []feedCursor{
		{Pinned: true, At: "2026-12-01T09:00:00.123Z", ID: 42},
		{At: "2026-12-01T09:00:00.123Z", ID: 42, Recent: true},
	} {
		var back feedCursor
		if err := decodeCursor(encodeCursor(c), &back); err != nil || back != c {
			t.Fatalf("round trip = %+v, %v", back, err)
		}
	}
	for _, bad := range []string{"%%%", "bm90IGpzb24", ""} {
		var v feedCursor
		if err := decodeCursor(bad, &v); !errors.Is(err, ErrValidation) {
			t.Errorf("decodeCursor(%q) accepted", bad)
		}
	}
	if _, err := cursorTime("yesterday"); !errors.Is(err, ErrValidation) {
		t.Error("a malformed cursor time was accepted")
	}
	if p, _ := likePattern(" 50%_off "); p != `%50\%\_off%` {
		t.Errorf("likePattern = %q", p)
	}
	if _, err := likePattern(strings.Repeat("x", maxSearchLen+1)); !errors.Is(err, ErrValidation) {
		t.Error("an overlong search was accepted")
	}
	if clip("abcdef", 4) != "abc…" || clip("abc", 4) != "abc" {
		t.Error("clip")
	}
}

// A booking's alert opens the page of its own module, and says so: a test
// or exam opens itself there
func TestScheduleAlertLinks(t *testing.T) {
	for _, c := range []struct {
		eventType  string
		id         int64
		path, page string
	}{
		{"test", 42, "/exams?event=42", "Exams"},
		{"exam", 9007199254740991, "/exams?event=9007199254740991", "Exams"},
		{"exam", 0, "/exams", "Exams"},
		{"test", -1, "/exams", "Exams"},
		{"event", 7, "/schedules", "Events"},
		{"event", 0, "/schedules", "Events"},
	} {
		if path, page := scheduleLink(c.eventType, c.id); path != c.path || page != c.page {
			t.Errorf("scheduleLink(%s, %d) = %s, %s; want %s, %s", c.eventType, c.id, path, page, c.path, c.page)
		}
	}
}

// Homework alerts open the homework page on what they are about, in the
// query forms the portal's deep links accept
func TestHomeworkAlertLinks(t *testing.T) {
	for _, c := range []struct {
		got, want string
	}{
		{HomeworkAssignmentLink(42), "/homework?assignment=42"},
		{HomeworkAssignmentLink(9007199254740991), "/homework?assignment=9007199254740991"},
		{HomeworkAssignmentLink(0), "/homework"},
		{LearningResourceLink(7), "/homework?resource=7"},
		{LearningResourceLink(-3), "/homework"},
	} {
		if c.got != c.want {
			t.Errorf("link %s, want %s", c.got, c.want)
		}
	}
	if key := homeworkFeedbackKey(5); key != "homework_feedback:5" {
		t.Errorf("feedback key %s", key)
	}
	if key := homeworkAssignmentKey(5); key != "homework_assignment:5" {
		t.Errorf("assignment key %s", key)
	}
	if key := learningResourceKey(5); key != "learning_resource:5" {
		t.Errorf("resource key %s", key)
	}
}

func TestHomeworkAlertWording(t *testing.T) {
	due := time.Date(2027, 1, 8, 11, 30, 0, 0, time.UTC)
	if got, want := homeworkDue(due, 330), "Friday, 8 January 2027, 17:00 (UTC+05:30)"; got != want {
		t.Errorf("due %q, want %q", got, want)
	}
	if got, want := homeworkDue(due, -300), "Friday, 8 January 2027, 06:30 (UTC-05:00)"; got != want {
		t.Errorf("due %q, want %q", got, want)
	}
	if got := homeworkDue(due, 0); got != "Friday, 8 January 2027, 11:30 (UTC)" {
		t.Errorf("due %q", got)
	}
	for v, want := range map[float64]string{8: "8", 7.5: "7.5", 7.25: "7.25", 0: "0", 100: "100"} {
		if got := formatMarks(v); got != want {
			t.Errorf("formatMarks(%v) = %q, want %q", v, got, want)
		}
	}
}
