package syllabus

import (
	"errors"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

func TestCompletionPercentage(t *testing.T) {
	for _, tc := range []struct {
		completed, total int
		want             float64
	}{
		{0, 0, 0},
		{3, 0, 0}, // nothing to complete
		{0, 7, 0},
		{1, 3, 33.3},
		{2, 3, 66.7},
		{1, 8, 12.5},
		{1, 16, 6.3}, // 6.25 rounds half up
		{3, 80, 3.8}, // 3.75
		{1, 160, 0.6},
		{1, 2000, 0.1}, // 0.05, a half PostgreSQL rounds up too
		{199, 200, 99.5},
		{1999, 2000, 100},
		{5, 5, 100},
		{6, 5, 100},
	} {
		if got := CompletionPercentage(tc.completed, tc.total); got != tc.want {
			t.Errorf("CompletionPercentage(%d, %d) = %v, want %v", tc.completed, tc.total, got, tc.want)
		}
	}
}

func TestProgressIsWeightedByPeriods(t *testing.T) {
	// A one-period chapter done and a nine-period chapter not: 10%, not the
	// 50% an average of chapter percentages would claim
	done := NewProgress(1, 1, 1, 1)
	pending := NewProgress(3, 0, 9, 0)
	sum := done.Plus(pending)
	if sum != (Progress{TotalTopics: 4, CompletedTopics: 1, TotalPeriods: 10, CompletedPeriods: 1, CompletionPercentage: 10}) {
		t.Fatalf("sum = %+v", sum)
	}
	// With every topic at one period it is the share of topics covered
	if p := NewProgress(3, 2, 3, 2); p.CompletionPercentage != 66.7 {
		t.Fatalf("unweighted = %v, want 66.7", p.CompletionPercentage)
	}
	if !NewProgress(2, 2, 5, 5).Complete() || NewProgress(0, 0, 0, 0).Complete() || NewProgress(2, 1, 2, 1).Complete() {
		t.Fatal("Complete misjudges")
	}
}

func TestNormalizeTopic(t *testing.T) {
	ptr := func(v int32) *int32 { return &v }
	str := func(v string) *string { return &v }

	in, msg := normalizeTopic(TopicDetails{Title: "  Ohm's Law  ", Description: " lab "})
	if msg != "" || in.Title != "Ohm's Law" || in.Description != "lab" || in.EstimatedPeriods != 1 || in.TargetDate.Valid {
		t.Fatalf("defaults: %+v %q", in, msg)
	}
	in, msg = normalizeTopic(TopicDetails{Title: "Lenses", EstimatedPeriods: ptr(50), TargetDate: str(" 2026-12-04 ")})
	if msg != "" || in.EstimatedPeriods != 50 || in.TargetDate.Time.Format(dateLayout) != "2026-12-04" {
		t.Fatalf("explicit: %+v %q", in, msg)
	}
	if in, msg = normalizeTopic(TopicDetails{Title: "Lenses", TargetDate: str("")}); msg != "" || in.TargetDate.Valid {
		t.Fatalf("empty date means none: %+v %q", in, msg)
	}
	// Lengths are counted in characters, as the columns count them
	if _, msg := normalizeTopic(TopicDetails{Title: strings.Repeat("é", maxTopicTitleLen)}); msg != "" {
		t.Fatalf("200 characters refused: %q", msg)
	}
	for name, req := range map[string]TopicDetails{
		"blank title":       {Title: "   "},
		"long title":        {Title: strings.Repeat("a", maxTopicTitleLen+1)},
		"long description":  {Title: "x", Description: strings.Repeat("a", maxDescriptionLen+1)},
		"zero periods":      {Title: "x", EstimatedPeriods: ptr(0)},
		"too many periods":  {Title: "x", EstimatedPeriods: ptr(51)},
		"negative periods":  {Title: "x", EstimatedPeriods: ptr(-3)},
		"bad date":          {Title: "x", TargetDate: str("04/12/2026")},
		"impossible date":   {Title: "x", TargetDate: str("2026-02-30")},
		"date with a clock": {Title: "x", TargetDate: str("2026-12-04T10:00:00Z")},
	} {
		if _, msg := normalizeTopic(req); msg == "" {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestNormalizeUnit(t *testing.T) {
	req := UnitDetails{Title: "\tReal Numbers \n", Description: "  Primes  "}
	if msg := normalizeUnit(&req); msg != "" || req.Title != "Real Numbers" || req.Description != "Primes" {
		t.Fatalf("trim: %+v %q", req, msg)
	}
	for name, req := range map[string]UnitDetails{
		"blank":            {Title: " "},
		"long title":       {Title: strings.Repeat("a", maxUnitTitleLen+1)},
		"long description": {Title: "x", Description: strings.Repeat("a", maxDescriptionLen+1)},
	} {
		if msg := normalizeUnit(&req); msg == "" {
			t.Errorf("%s: accepted", name)
		}
	}
	ok := UnitDetails{Title: strings.Repeat("ü", maxUnitTitleLen)}
	if msg := normalizeUnit(&ok); msg != "" {
		t.Fatalf("150 characters refused: %q", msg)
	}
}

func TestNormalizeProgress(t *testing.T) {
	yes := true
	if msg := normalizeProgress(&ProgressRequest{}); msg == "" {
		t.Fatal("missing is_completed accepted")
	}
	note := "  Covered examples 1–5  "
	req := ProgressRequest{IsCompleted: &yes, Remarks: &note}
	if msg := normalizeProgress(&req); msg != "" || *req.Remarks != "Covered examples 1–5" {
		t.Fatalf("trim: %q %q", *req.Remarks, msg)
	}
	long := strings.Repeat("a", maxRemarksLen+1)
	if msg := normalizeProgress(&ProgressRequest{IsCompleted: &yes, Remarks: &long}); msg == "" {
		t.Fatal("long remarks accepted")
	}
}

func TestValidateIDs(t *testing.T) {
	if msg := validateIDs([]int64{3, 1, 2}, "unit_ids"); msg != "" {
		t.Fatalf("valid ids refused: %q", msg)
	}
	tooMany := make([]int64, maxReorderIDs+1)
	for i := range tooMany {
		tooMany[i] = int64(i + 1)
	}
	for name, ids := range map[string][]int64{
		"empty":     {},
		"nil":       nil,
		"zero":      {1, 0},
		"negative":  {-1},
		"duplicate": {4, 5, 4},
		"too many":  tooMany,
	} {
		if msg := validateIDs(ids, "unit_ids"); msg == "" {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestValidateCopy(t *testing.T) {
	zero, two := int32(0), int32(2)
	if msg := validateCopy(CopyCurriculumRequest{SourceTermID: 1, TargetTermID: 2, GradeID: &two}); msg != "" {
		t.Fatalf("valid copy refused: %q", msg)
	}
	for name, req := range map[string]CopyCurriculumRequest{
		"no source":  {TargetTermID: 2},
		"no target":  {SourceTermID: 1},
		"same term":  {SourceTermID: 3, TargetTermID: 3},
		"bad grade":  {SourceTermID: 1, TargetTermID: 2, GradeID: &zero},
		"bad course": {SourceTermID: 1, TargetTermID: 2, CourseID: &zero},
	} {
		if msg := validateCopy(req); msg == "" {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestSameMembers(t *testing.T) {
	if err := sameMembers([]int64{1, 2, 3}, []int64{3, 1, 2}, "unit_ids", "chapters"); err != nil {
		t.Fatalf("same set refused: %v", err)
	}
	if err := sameMembers([]int64{1, 2, 3}, []int64{3, 1}, "unit_ids", "chapters"); !errors.Is(err, ErrOrderChanged) {
		t.Fatalf("missing id: %v, want ErrOrderChanged", err)
	}
	if err := sameMembers([]int64{1, 2}, []int64{2, 1, 99}, "unit_ids", "chapters"); !errors.Is(err, ErrInvalidReference) {
		t.Fatalf("foreign id: %v, want ErrInvalidReference", err)
	}
}

func TestDemoCurriculumFitsTheSchema(t *testing.T) {
	for _, band := range []struct {
		name  string
		level int32
	}{{"primary", 1}, {"secondary", 10}} {
		for _, code := range demoCourseCodes {
			units := demoCurriculum(band.level, code)
			if len(units) < 4 {
				t.Errorf("%s %s: %d chapters, want at least 4", band.name, code, len(units))
			}
			seen := map[string]bool{}
			for _, u := range units {
				if seen[u.Title] {
					t.Errorf("%s %s: chapter %q twice", band.name, code, u.Title)
				}
				seen[u.Title] = true
				if n := utf8.RuneCountInString(u.Title); n == 0 || n > maxUnitTitleLen {
					t.Errorf("%s %s: chapter title %q has %d characters", band.name, code, u.Title, n)
				}
				if utf8.RuneCountInString(u.Description) > maxDescriptionLen {
					t.Errorf("%s %s: chapter %q description too long", band.name, code, u.Title)
				}
				if len(u.Topics) < 2 {
					t.Errorf("%s %s: chapter %q has %d topics", band.name, code, u.Title, len(u.Topics))
				}
				for _, topic := range u.Topics {
					if n := utf8.RuneCountInString(topic.Title); n == 0 || n > maxTopicTitleLen {
						t.Errorf("%s %s: topic title %q has %d characters", band.name, code, topic.Title, n)
					}
					if topic.Periods < minPeriods || topic.Periods > maxPeriods {
						t.Errorf("%s %s: topic %q weighs %d periods", band.name, code, topic.Title, topic.Periods)
					}
				}
			}
		}
	}
	if demoCurriculum(7, "UNKNOWN") != nil {
		t.Fatal("a course without demo content got some")
	}
}

func TestDemoCoveredIsSteadyAndPartial(t *testing.T) {
	for section := int64(1); section < 200; section++ {
		n := demoCovered(section, 3, 0.5, 20)
		if n < 2 || n > 18 {
			t.Fatalf("section %d covered %d of 20 halfway through the term", section, n)
		}
		if n != demoCovered(section, 3, 0.5, 20) {
			t.Fatalf("section %d: not deterministic", section)
		}
	}
	// Sections differ
	if demoCovered(1, 3, 0.5, 40) == demoCovered(2, 3, 0.5, 40) && demoCovered(2, 3, 0.5, 40) == demoCovered(3, 3, 0.5, 40) {
		t.Fatal("every section covered the same")
	}
}

func TestSchoolDaysAndSpread(t *testing.T) {
	sat := time.Date(2026, time.November, 28, 15, 0, 0, 0, time.UTC)
	if got := schoolDayOnOrBefore(sat); got.Weekday() != time.Friday || got.Day() != 27 {
		t.Fatalf("Saturday -> %v", got)
	}
	if got := schoolDayOnOrBefore(sat.AddDate(0, 0, 1)); got.Weekday() != time.Friday || got.Day() != 27 {
		t.Fatalf("Sunday -> %v", got)
	}
	from := time.Date(2026, time.June, 1, 0, 0, 0, 0, time.UTC)
	to := from.AddDate(0, 0, 40)
	prev := from
	for i := range 3 {
		at := spread(from, to, i, 3)
		if !at.After(prev) || !at.Before(to) {
			t.Fatalf("spread %d = %v", i, at)
		}
		prev = at
	}
}
