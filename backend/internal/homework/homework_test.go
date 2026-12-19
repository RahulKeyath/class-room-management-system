package homework

import (
	"errors"
	"math"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
)

func TestSharedHomeworkSQLBlocksAreIdentical(t *testing.T) {
	raw, err := os.ReadFile("../../sql/queries/homework.sql")
	if err != nil {
		t.Fatalf("read queries: %v", err)
	}
	src := string(raw)
	copies := map[string]int{
		// ListMyAssignmentsCursor, CheckAssignmentVisibleForLearner,
		// ListMyResourcesCursor, CheckResourceVisibleForLearner, GetMyHomeworkSummary
		"homework_learner_scope": 5,
		// ListMyAssignmentsCursor, CheckAssignmentVisibleForLearner, GetMyHomeworkSummary
		"homework_assignment_candidates":  3,
		"homework_assignment_eligibility": 3,
		// ListMyAssignmentsCursor, GetMyHomeworkSummary
		"homework_learner_state": 2,
		// ListMyResourcesCursor, CheckResourceVisibleForLearner, GetMyHomeworkSummary
		"homework_resource_candidates":  3,
		"homework_resource_eligibility": 3,
		// GetHomeworkAssignmentByID, ListAssignmentsCursor, ListMyAssignmentsCursor
		"homework_assignment_columns": 3,
		// GetLearningResourceByID, ListResourcesCursor, ListMyResourcesCursor
		"homework_resource_columns": 3,
		// GetSubmissionByAssignmentAndStudent, GetSubmissionByID
		"homework_submission_columns": 2,
		// ListAssignmentExpectedRosterCursor, GetAssignmentRosterSummary
		"homework_roster": 2,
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
	block := func(name string) []string {
		re := regexp.MustCompile(`(?s)-- shared:` + name + `:begin\n(.*?)-- shared:` + name + `:end`)
		var out []string
		for _, m := range re.FindAllStringSubmatch(src, -1) {
			out = append(out, m[1])
		}
		return out
	}
	for name, want := range copies {
		found := block(name)
		if len(found) != want {
			t.Errorf("%s: %d copies, want %d", name, len(found), want)
			continue
		}
		first := normalize(found[0])
		if first == "" {
			t.Errorf("%s: empty block", name)
		}
		for i, f := range found[1:] {
			if normalize(f) != first {
				t.Errorf("%s: copy %d differs from the first", name, i+2)
			}
		}
	}
	// Drafts and archived work never reach learners
	if b := block("homework_assignment_eligibility"); len(b) == 0 || !strings.Contains(b[0], "a.status IN ('published', 'closed')") {
		t.Error("the assignment eligibility block lets drafts or archived work through")
	}
	if b := block("homework_resource_eligibility"); len(b) == 0 || !strings.Contains(b[0], "r.status = 'published'") {
		t.Error("the resource eligibility block lets drafts or archived resources through")
	}
	// Only active learners have a scope at all
	if b := block("homework_learner_scope"); len(b) == 0 || !strings.Contains(b[0], "s.enrollment_status = 'active'") {
		t.Error("the learner scope admits inactive learners")
	}
}

func assignmentInput() AssignmentInput {
	return AssignmentInput{
		Title: "  Fractions worksheet ", AssignmentType: TypeWorksheet, CourseID: 3,
		AudienceType: AudienceSections, DueAt: "2027-01-08T17:00:00+05:30",
		Targets: []TargetRef{{Type: TargetSection, ID: 9}, {Type: TargetSection, ID: 4}, {Type: TargetSection, ID: 9}},
	}
}

func TestNormalizeAssignment(t *testing.T) {
	d, err := normalizeAssignment(assignmentInput(), StatusDraft)
	if err != nil {
		t.Fatalf("normalize: %v", err)
	}
	if d.title != "Fractions worksheet" || d.mode != ModeFileOrText || !d.notify {
		t.Errorf("defaults not applied: %+v", d)
	}
	if len(d.targets) != 2 || d.targets[0].ID != 4 || d.targets[1].ID != 9 {
		t.Errorf("targets not deduplicated and sorted: %+v", d.targets)
	}
	if d.offset != 330 || !d.dueAt.Equal(time.Date(2027, 1, 8, 11, 30, 0, 0, time.UTC)) {
		t.Errorf("due time %v offset %d", d.dueAt, d.offset)
	}

	cases := map[string]func(*AssignmentInput){
		"no title":             func(in *AssignmentInput) { in.Title = "  " },
		"multi-line title":     func(in *AssignmentInput) { in.Title = "a\nb" },
		"unknown type":         func(in *AssignmentInput) { in.AssignmentType = "essay" },
		"no course":            func(in *AssignmentInput) { in.CourseID = 0 },
		"school-wide":          func(in *AssignmentInput) { in.AudienceType = AudienceSchool; in.Targets = nil },
		"no targets":           func(in *AssignmentInput) { in.Targets = nil },
		"mismatched targets":   func(in *AssignmentInput) { in.Targets = []TargetRef{{Type: TargetGrade, ID: 1}} },
		"no due time":          func(in *AssignmentInput) { in.DueAt = "" },
		"due without offset":   func(in *AssignmentInput) { in.DueAt = "2027-01-08T17:00:00" },
		"cutoff without late":  func(in *AssignmentInput) { c := "2027-01-09T17:00:00Z"; in.LateCutoffAt = &c },
		"unknown mode":         func(in *AssignmentInput) { in.SubmissionMode = "carrier_pigeon" },
		"zero marks":           func(in *AssignmentInput) { m := 0.0; in.MaxMarks = &m },
		"too many marks":       func(in *AssignmentInput) { m := 1000.5; in.MaxMarks = &m },
		"three decimal marks":  func(in *AssignmentInput) { m := 10.125; in.MaxMarks = &m },
		"NaN marks":            func(in *AssignmentInput) { m := math.NaN(); in.MaxMarks = &m },
		"marks without work":   func(in *AssignmentInput) { m := 10.0; in.MaxMarks = &m; in.SubmissionMode = ModeNone },
		"javascript link":      func(in *AssignmentInput) { in.Attachments = []AttachmentInput{{ExternalURL: "javascript:alert(1)"}} },
		"too many attachments": func(in *AssignmentInput) { in.Attachments = make([]AttachmentInput, MaxAttachments+1) },
		"cutoff before due": func(in *AssignmentInput) {
			late := true
			c := "2027-01-08T10:00:00Z"
			in.AllowLateSubmissions, in.LateCutoffAt = &late, &c
		},
	}
	for name, mutate := range cases {
		in := assignmentInput()
		mutate(&in)
		if _, err := normalizeAssignment(in, StatusDraft); !errors.Is(err, ErrValidation) {
			t.Errorf("%s: got %v, want a validation error", name, err)
		}
	}
}

func TestCleanURL(t *testing.T) {
	for _, ok := range []string{"https://example.org/notes.pdf", "http://example.org", "HTTPS://Example.org/a?b=c#d"} {
		if _, err := cleanURL("link", ok); err != nil {
			t.Errorf("%q refused: %v", ok, err)
		}
	}
	for _, bad := range []string{
		"", "javascript:alert(1)", "data:text/html,<script>", "ftp://example.org/x", "/relative/path",
		"https://", "https:///path", "https://user:pass@example.org", "https://exa mple.org", "https://example.org/\x00",
		"vbscript:msgbox", "//example.org/x", "https://example.org/" + strings.Repeat("a", MaxURLLen),
	} {
		if _, err := cleanURL("link", bad); !errors.Is(err, ErrValidation) {
			t.Errorf("%q accepted", bad)
		}
	}
}

func TestNormalizeAttachments(t *testing.T) {
	id := int64(7)
	atts, err := normalizeAttachments([]AttachmentInput{
		{FileObjectID: &id, Label: "Sheet"},
		{ExternalURL: " https://example.org/video ", Label: "Video"},
	})
	if err != nil {
		t.Fatalf("normalize: %v", err)
	}
	if len(atts) != 2 || atts[0].kind != AttachmentFile || atts[1].kind != AttachmentLink || atts[1].url != "https://example.org/video" {
		t.Errorf("attachments: %+v", atts)
	}
	if ids := fileIDsOf(atts); len(ids) != 1 || ids[0] != 7 {
		t.Errorf("file ids: %v", ids)
	}
	for name, in := range map[string][]AttachmentInput{
		"both":       {{FileObjectID: &id, ExternalURL: "https://example.org"}},
		"neither":    {{Label: "nothing"}},
		"twice":      {{FileObjectID: &id}, {FileObjectID: &id}},
		"bad id":     {{FileObjectID: new(int64)}},
		"long label": {{ExternalURL: "https://example.org", Label: strings.Repeat("x", MaxLabelLen+1)}},
	} {
		if _, err := normalizeAttachments(in); !errors.Is(err, ErrValidation) {
			t.Errorf("%s: got %v", name, err)
		}
	}
}

func TestCheckSubmissionMode(t *testing.T) {
	id := int64(1)
	file := []attachment{{fileID: id, kind: AttachmentFile}}
	link := []attachment{{kind: AttachmentLink, url: "https://example.org"}}
	fileAndLink := append(append([]attachment{}, file...), link...)
	cases := []struct {
		name   string
		mode   string
		text   string
		atts   []attachment
		handIn bool
		want   error
	}{
		{"file only, with a file", ModeFileOnly, "", file, true, nil},
		{"file only, a link alone", ModeFileOnly, "", link, true, ErrValidation},
		{"file only, text", ModeFileOnly, "hello", file, true, ErrValidation},
		{"file only, empty draft", ModeFileOnly, "", nil, false, nil},
		{"file only, a file draft", ModeFileOnly, "", file, false, nil},
		{"file only, a link in a draft", ModeFileOnly, "", link, false, ErrValidation},
		{"file only, a file and a link", ModeFileOnly, "", fileAndLink, true, ErrValidation},
		{"file only, a file and a link in a draft", ModeFileOnly, "", fileAndLink, false, ErrValidation},
		{"text only, text", ModeTextOnly, "hello", nil, true, nil},
		{"text only, empty", ModeTextOnly, "", nil, true, ErrValidation},
		{"text only, attachments", ModeTextOnly, "hello", file, true, ErrValidation},
		{"either, text", ModeFileOrText, "hello", nil, true, nil},
		{"either, a link", ModeFileOrText, "", link, true, nil},
		{"either, nothing", ModeFileOrText, "", nil, true, ErrValidation},
		{"either, empty draft", ModeFileOrText, "", nil, false, nil},
		{"no submissions", ModeNone, "hello", nil, true, ErrInvalidState},
	}
	for _, c := range cases {
		err := checkSubmissionMode(c.mode, c.text, c.atts, c.handIn)
		if (c.want == nil) != (err == nil) || c.want != nil && !errors.Is(err, c.want) {
			t.Errorf("%s: got %v, want %v", c.name, err, c.want)
		}
	}
}

func TestFormatUploadLimit(t *testing.T) {
	for limit, want := range map[int64]string{
		1000:       "1000 bytes",
		4096:       "4 KiB",
		512 << 10:  "512 KiB",
		1536 << 10: "1.5 MiB",
		20 << 20:   "20 MiB",
		// rounded down: never more than the limit allows
		(1 << 20) + (1<<20)*99/100: "1.9 MiB",
	} {
		if got := formatUploadLimit(limit); got != want {
			t.Errorf("formatUploadLimit(%d) = %q, want %q", limit, got, want)
		}
	}
	if got := tooLargeMessage(4096); got != "a file must be at most 4 KiB" {
		t.Errorf("tooLargeMessage(4096) = %q", got)
	}
}

func TestSubmitWindow(t *testing.T) {
	due := time.Date(2027, 1, 8, 12, 0, 0, 0, time.UTC)
	cutoff := pgtype.Timestamptz{Time: due.Add(24 * time.Hour), Valid: true}
	cases := []struct {
		name             string
		status, mode     string
		now              time.Time
		allowLate        bool
		cutoff           pgtype.Timestamptz
		wantOK, wantLate bool
	}{
		{"on time", StatusPublished, ModeFileOrText, due.Add(-time.Hour), false, pgtype.Timestamptz{}, true, false},
		{"exactly due", StatusPublished, ModeFileOrText, due, false, pgtype.Timestamptz{}, true, false},
		{"late, refused", StatusPublished, ModeFileOrText, due.Add(time.Minute), false, pgtype.Timestamptz{}, false, true},
		{"late, allowed", StatusPublished, ModeFileOrText, due.Add(time.Hour), true, cutoff, true, true},
		{"late, no cutoff", StatusPublished, ModeFileOrText, due.Add(90 * 24 * time.Hour), true, pgtype.Timestamptz{}, true, true},
		{"past the cutoff", StatusPublished, ModeFileOrText, due.Add(25 * time.Hour), true, cutoff, false, true},
		{"closed", StatusClosed, ModeFileOrText, due.Add(-time.Hour), true, cutoff, false, false},
		{"draft", StatusDraft, ModeFileOrText, due.Add(-time.Hour), false, pgtype.Timestamptz{}, false, false},
		{"no submissions", StatusPublished, ModeNone, due.Add(-time.Hour), false, pgtype.Timestamptz{}, false, false},
	}
	for _, c := range cases {
		ok, late, reason := submitWindow(c.status, c.mode, due, c.allowLate, c.cutoff, c.now)
		if ok != c.wantOK || late != c.wantLate {
			t.Errorf("%s: ok=%v late=%v (%s), want ok=%v late=%v", c.name, ok, late, reason, c.wantOK, c.wantLate)
		}
		if !ok && reason == "" {
			t.Errorf("%s: refused without a reason", c.name)
		}
	}
}

func TestCursorRoundTrip(t *testing.T) {
	c := pageCursor{At: "2027-01-08T11:30:00.123Z", Name: "Asha", Pinned: true, ID: 42}
	got, err := decodeCursor(encodeCursor(c))
	if err != nil || got != c {
		t.Fatalf("round trip: %+v, %v", got, err)
	}
	for _, bad := range []string{"", "not base64!", "e30", encodeCursor(pageCursor{ID: 0})} {
		if _, err := decodeCursor(bad); !errors.Is(err, ErrValidation) {
			t.Errorf("%q decoded", bad)
		}
	}
}

func TestOptNumeric(t *testing.T) {
	var n pgtype.Numeric
	if optNumeric(n) != nil {
		t.Error("NULL read as a number")
	}
	if err := n.Scan("7.50"); err != nil {
		t.Fatal(err)
	}
	if v := optNumeric(n); v == nil || *v != 7.5 {
		t.Errorf("7.50 read as %v", v)
	}
}

func TestLikePattern(t *testing.T) {
	if p, err := likePattern(" 50%_off "); err != nil || p != `%50\%\_off%` {
		t.Errorf("pattern %q, %v", p, err)
	}
	if p, _ := likePattern("   "); p != "" {
		t.Errorf("blank search %q", p)
	}
	if _, err := likePattern(strings.Repeat("a", maxSearchLen+1)); !errors.Is(err, ErrValidation) {
		t.Error("an overlong search was accepted")
	}
}
