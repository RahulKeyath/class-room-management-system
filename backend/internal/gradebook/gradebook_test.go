package gradebook

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/RahulKeyath/class-room-management-system/backend/internal/auth"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/db"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/httpx"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/rbac"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/role"
)

const testSecret = "test-secret"

func signedRequest(t *testing.T, method, target string, body io.Reader, institutionID int32, userID int64, role string) *http.Request {
	t.Helper()
	token, err := jwt.NewWithClaims(jwt.SigningMethodHS256, auth.Claims{
		UserID:           userID,
		InstitutionID:    institutionID,
		RoleSlug:         role,
		RegisteredClaims: jwt.RegisteredClaims{ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Hour))},
	}).SignedString([]byte(testSecret))
	if err != nil {
		t.Fatalf("sign token: %v", err)
	}
	req := httptest.NewRequest(method, target, body)
	req.Header.Set("Authorization", "Bearer "+token)
	return req
}

func TestDeriveGrade(t *testing.T) {
	for _, tc := range []struct {
		marks, total float64
		want         string
	}{
		{100, 100, "A+"}, {90, 100, "A+"}, {89.99, 100, "A"}, {80, 100, "A"},
		{79.5, 100, "B+"}, {70, 100, "B+"}, {69, 100, "B"}, {60, 100, "B"},
		{59, 100, "C"}, {50, 100, "C"}, {49.99, 100, "F"}, {0, 100, "F"},
		{22.5, 25, "A+"}, {17.5, 25, "B+"}, {12, 25, "F"},
		{10, 0, "F"},
	} {
		if got := DeriveGrade(tc.marks, tc.total); got != tc.want {
			t.Errorf("DeriveGrade(%g, %g) = %s, want %s", tc.marks, tc.total, got, tc.want)
		}
	}
}

func TestMasteryBand(t *testing.T) {
	for _, tc := range []struct {
		pct         float64
		band, next  string
		pointsShort float64
	}{
		// Mastery aims at a full 100%
		{100, BandMastery, BandPeak, 0}, {99.9, BandMastery, BandPeak, 0.1}, {95.5, BandMastery, BandPeak, 4.5}, {90, BandMastery, BandPeak, 10},
		{89.9, BandAdvanced, BandMastery, 0.1}, {80, BandAdvanced, BandMastery, 10},
		{77.6, BandProficient, BandAdvanced, 2.4}, {70, BandProficient, BandAdvanced, 10},
		{69.9, BandDeveloping, BandProficient, 0.1}, {60, BandDeveloping, BandProficient, 10},
		{59.9, BandFoundational, BandDeveloping, 0.1}, {0, BandFoundational, BandDeveloping, 60},
	} {
		band, next, short := MasteryBand(tc.pct)
		if band != tc.band || next != tc.next || short != tc.pointsShort {
			t.Errorf("MasteryBand(%g) = %s, %s, %g; want %s, %s, %g", tc.pct, band, next, short, tc.band, tc.next, tc.pointsShort)
		}
	}
}

func TestStabilityLabel(t *testing.T) {
	for spread, want := range map[float64]string{0: "Steady", 4.9: "Steady", 5: "Moderate", 11.9: "Moderate", 12: "Fluctuating", 30: "Fluctuating"} {
		if got := stabilityLabel(spread, "Steady"); got != want {
			t.Errorf("stabilityLabel(%g) = %s, want %s", spread, got, want)
		}
	}
}

func TestCalibratingLabel(t *testing.T) {
	for n, want := range map[int]string{0: "Calibrating baseline (0 results)", 1: "Calibrating baseline (1 result)", 2: "Calibrating baseline (2 results)"} {
		if got := calibratingLabel(n); got != want {
			t.Errorf("calibratingLabel(%d) = %q, want %q", n, got, want)
		}
	}
}

func TestGrowthVelocity(t *testing.T) {
	month := func(m time.Month, score float64) monthScore {
		return monthScore{month: time.Date(2026, m, 1, 0, 0, 0, 0, time.UTC), score: score}
	}
	for name, tc := range map[string]struct {
		months []monthScore
		want   float64
		n      int
	}{
		"none":   {nil, 0, 0},
		"one":    {[]monthScore{month(time.September, 70)}, 0, 0},
		"two":    {[]monthScore{month(time.October, 65.7), month(time.November, 81.5)}, 15.8, 2},
		"a gap":  {[]monthScore{month(time.September, 60), month(time.November, 70)}, 5, 2},
		"three":  {[]monthScore{month(time.September, 70), month(time.October, 74), month(time.November, 78)}, 4, 3},
		"a dip":  {[]monthScore{month(time.September, 70), month(time.October, 60), month(time.November, 76)}, 3, 3},
		"steady": {[]monthScore{month(time.September, 70), month(time.October, 70), month(time.November, 70)}, 0, 3},
		"only the latest three": {
			// A weak first month (one easy quiz, say) no longer sets the whole trend
			[]monthScore{month(time.August, 95), month(time.September, 70), month(time.October, 72), month(time.November, 74)}, 2, 3,
		},
		"across a year": {
			[]monthScore{{month: time.Date(2026, time.December, 1, 0, 0, 0, 0, time.UTC), score: 60}, {month: time.Date(2027, time.January, 1, 0, 0, 0, 0, time.UTC), score: 66}},
			6, 2,
		},
	} {
		got, n := growthVelocity(tc.months)
		if got != tc.want || n != tc.n {
			t.Errorf("%s: growthVelocity = %v over %d months, want %v over %d", name, got, n, tc.want, tc.n)
		}
	}
}

func TestTargetMilestone(t *testing.T) {
	insight := func(subject string, score float64) SubjectSelfInsight {
		in := SubjectSelfInsight{Subject: subject, Score: score}
		in.MasteryTier, in.TargetNextTier, in.PointsToNextTier = MasteryBand(score)
		return in
	}
	for want, subjects := range map[string][]SubjectSelfInsight{
		"":                                   nil,
		"2.0 pts to Mastery Band in Physics": {insight("Mathematics", 95), insight("Physics", 88), insight("Art", 75)},
		"1.5 pts to 100% Peak Mastery in Physics":       {insight("Mathematics", 92), insight("Physics", 98.5), insight("Art", 100)},
		"Peak Mastery Achieved (100%) in every subject": {insight("Mathematics", 100), insight("Art", 100)},
	} {
		if got := targetMilestone(subjects); got != want {
			t.Errorf("targetMilestone = %q, want %q", got, want)
		}
	}
}

func TestPassedResult(t *testing.T) {
	str := func(p *bool) string {
		if p == nil {
			return "nil"
		}
		return strconv.FormatBool(*p)
	}
	for name, tc := range map[string]struct {
		marks           *float64
		absent, excused bool
		want            string
	}{
		"passed":           {new(20.0), false, false, "true"},
		"failed":           {new(19.5), false, false, "false"},
		"absent":           {nil, true, false, "false"},
		"excused":          {nil, true, true, "nil"},
		"nothing recorded": {nil, false, false, "nil"},
	} {
		if got := str(passedResult(tc.marks, tc.absent, tc.excused, 20)); got != tc.want {
			t.Errorf("%s: got %s, want %s", name, got, tc.want)
		}
	}
}

func TestExactMeans(t *testing.T) {
	if scaled(86.7, 1) != 867 || scaled(2.87, 2) != 287 || scaled(0.1+0.2, 1) != 3 {
		t.Errorf("scaled: %d %d %d", scaled(86.7, 1), scaled(2.87, 2), scaled(0.1+0.2, 1))
	}
	// 3.015 is exactly halfway, and rounds up however the four GPAs were added;
	// as a float sum it could land either side
	for _, tc := range []struct {
		sum, n int64
		places int
		want   float64
	}{{1206, 4, 2, 3.02}, {1377, 5, 2, 2.75}, {3000, 5, 1, 60}, {1001, 2, 1, 50.1}, {0, 3, 1, 0}} {
		if got := meanOf(tc.sum, tc.n, tc.places); got != tc.want {
			t.Errorf("meanOf(%d, %d, %d) = %v, want %v", tc.sum, tc.n, tc.places, got, tc.want)
		}
	}
}

func TestLearningStyle(t *testing.T) {
	seen := map[string]bool{}
	for _, kind := range []AssessmentType{TypeExam, TypeMidterm, TypeFinal, TypeQuiz, TypeAssignment, TypeProject} {
		style := kind.LearningStyle()
		if style == "" || seen[style] {
			t.Errorf("%s has learning style %q, shared or empty", kind, style)
		}
		seen[style] = true
	}
}

func TestValidFeedFilter(t *testing.T) {
	for filter, want := range map[string]bool{"graded": true, "pending": true, "absent": true, "excused": true, "upcoming": true, "recent": true, "": false, "draft": false, "Graded": false} {
		if ValidFeedFilter(filter) != want {
			t.Errorf("ValidFeedFilter(%q) = %v", filter, !want)
		}
	}
}

// The gradebook's grading routes need academics.grades or gradebook.oversight:
// administrators, staff and teachers by default
func TestGradingNeedsGradesOrOversight(t *testing.T) {
	for slug, want := range map[string]int{
		"admin":   http.StatusNoContent,
		"staff":   http.StatusNoContent,
		"teacher": http.StatusNoContent,
		"student": http.StatusForbidden,
		"parent":  http.StatusForbidden,
	} {
		next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusNoContent) })
		rec := httptest.NewRecorder()
		auth.AuthMiddleware(testSecret, auth.WithPermissionsFor(func(c *auth.Claims) rbac.Set { return role.DefaultPermissionsFor(c.RoleSlug) }))(httpx.RequireAnyPermission(rbac.AcademicsGrades, rbac.GradebookOversight)(next)).
			ServeHTTP(rec, signedRequest(t, http.MethodGet, "/", nil, 3, 7, slug))
		if rec.Code != want {
			t.Errorf("role %s: got status %d, want %d", slug, rec.Code, want)
		}
	}
}

func TestNormalizeAssessment(t *testing.T) {
	valid := func() CreateAssessmentRequest {
		return CreateAssessmentRequest{
			AcademicTermID: 1, GradeID: 2, CourseID: 3,
			AssessmentDetails: AssessmentDetails{
				Title: "  Unit Test 3 ", TotalMarks: 50, PassingMarks: 20, AssessmentDate: "2026-11-20",
			},
		}
	}
	req := valid()
	date, msg := normalizeAssessment(&req)
	if msg != "" {
		t.Fatalf("valid assessment rejected: %s", msg)
	}
	if date.Format(dateLayout) != "2026-11-20" || req.Title != "Unit Test 3" || req.AssessmentType != TypeExam || req.WeightPercentage != 100 {
		t.Errorf("assessment not normalized: %+v", req)
	}

	for name, mutate := range map[string]func(*CreateAssessmentRequest){
		"missing term":     func(r *CreateAssessmentRequest) { r.AcademicTermID = 0 },
		"missing grade":    func(r *CreateAssessmentRequest) { r.GradeID = 0 },
		"bad section":      func(r *CreateAssessmentRequest) { r.SectionID = new(int64(0)) },
		"missing course":   func(r *CreateAssessmentRequest) { r.CourseID = 0 },
		"blank title":      func(r *CreateAssessmentRequest) { r.Title = "   " },
		"bad type":         func(r *CreateAssessmentRequest) { r.AssessmentType = "viva" },
		"zero total":       func(r *CreateAssessmentRequest) { r.TotalMarks = 0 },
		"total too large":  func(r *CreateAssessmentRequest) { r.TotalMarks = 1000 },
		"passing > total":  func(r *CreateAssessmentRequest) { r.PassingMarks = 51 },
		"negative passing": func(r *CreateAssessmentRequest) { r.PassingMarks = -1 },
		"weight over 100":  func(r *CreateAssessmentRequest) { r.WeightPercentage = 101 },
		"bad date":         func(r *CreateAssessmentRequest) { r.AssessmentDate = "20/11/2026" },
	} {
		req := valid()
		mutate(&req)
		if _, msg := normalizeAssessment(&req); msg == "" {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestNormalizeMarks(t *testing.T) {
	valid := func() SaveMarksRequest {
		return SaveMarksRequest{AssessmentID: 4, Marks: []MarkEntryItem{
			{StudentID: 1, MarksObtained: new(78.456), Remarks: "  Neat working "},
			{StudentID: 2, IsAbsent: true},
			{StudentID: 3}, // clears the result
		}}
	}
	req := valid()
	if msg := normalizeMarks(&req); msg != "" {
		t.Fatalf("valid marks rejected: %s", msg)
	}
	if *req.Marks[0].MarksObtained != 78.46 || req.Marks[0].Remarks != "Neat working" {
		t.Errorf("marks not normalized: %+v", req.Marks[0])
	}

	for name, mutate := range map[string]func(*SaveMarksRequest){
		"missing assessment": func(r *SaveMarksRequest) { r.AssessmentID = 0 },
		"no marks":           func(r *SaveMarksRequest) { r.Marks = nil },
		"missing student":    func(r *SaveMarksRequest) { r.Marks[0].StudentID = 0 },
		"duplicate student":  func(r *SaveMarksRequest) { r.Marks[1].StudentID = 1 },
		"absent with marks":  func(r *SaveMarksRequest) { r.Marks[1].MarksObtained = new(10.0) },
		"excused, not absent": func(r *SaveMarksRequest) {
			r.Marks[0].MarksObtained, r.Marks[0].IsExcused = nil, true
		},
		"negative marks": func(r *SaveMarksRequest) { r.Marks[0].MarksObtained = new(-1.0) },
		"long remarks":   func(r *SaveMarksRequest) { r.Marks[0].Remarks = string(make([]byte, 256)) },
	} {
		req := valid()
		mutate(&req)
		if msg := normalizeMarks(&req); msg == "" {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestSummarizeSubjects(t *testing.T) {
	marks := func(v float64) pgtype.Numeric {
		var n pgtype.Numeric
		if err := n.Scan(strconv.FormatFloat(v, 'f', -1, 64)); err != nil {
			t.Fatalf("numeric: %v", err)
		}
		return n
	}
	row := func(course int32, name string, total, passing, weight float64, got *float64, absent bool, remarks string) db.GetStudentReportCardRow {
		r := db.GetStudentReportCardRow{
			CourseID: course, CourseName: name, Credits: 1, TotalMarks: total, PassingMarks: passing,
			WeightPercentage: weight, IsAbsent: absent, Remarks: remarks, AssessmentTitle: fmt.Sprintf("%s test %g", name, weight),
		}
		if got != nil {
			r.MarksObtained = marks(*got)
		}
		return r
	}
	excused := func(r db.GetStudentReportCardRow) db.GetStudentReportCardRow {
		r.IsExcused = true
		return r
	}
	subjects := summarizeSubjects([]db.GetStudentReportCardRow{
		// Newest first within a course
		excused(row(1, "Mathematics", 50, 20, 45, nil, true, "")),
		row(1, "Mathematics", 100, 40, 40, new(90.0), false, "Excellent"),
		row(1, "Mathematics", 25, 10, 15, new(15.0), false, "Revise fractions"),
		row(2, "Physics", 100, 40, 60, nil, true, ""),
		row(2, "Physics", 100, 40, 40, new(80.0), false, "Good"),
		excused(row(3, "Art", 20, 8, 100, nil, true, "Medical leave")),
		// A heavy quiz with a high pass mark, a light exam with a low one
		row(4, "Biology", 10, 8, 90, new(6.0), false, "Revise the quiz topics"),
		row(4, "Biology", 100, 40, 10, new(100.0), false, ""),
	})
	if len(subjects) != 4 {
		t.Fatalf("got %d subjects", len(subjects))
	}
	math, phy, art, bio := subjects[0], subjects[1], subjects[2], subjects[3]
	// The excused absence is left out, weight, marks and all: (40×90% + 15×60%) / 55 = 81.8%
	if math.Percentage != 81.8 || math.Grade != "A" || math.MarksObtained != 105 || math.TotalMarks != 125 || math.Excused ||
		!math.Passed || len(math.Assessments) != 3 || !math.Assessments[0].IsExcused {
		t.Errorf("mathematics: %+v", math)
	}
	// Only the latest assessment's remark stands for the subject: the latest
	// here (the excused test) has none, so the older "Excellent" is not shown
	if math.Remarks != "" || math.RemarksAssessment != "" {
		t.Errorf("mathematics remark: %q from %q", math.Remarks, math.RemarksAssessment)
	}
	// An unexcused absence counts as zero: (60×0 + 40×80%) / 100 = 32%, under the 40% pass mark
	if phy.Percentage != 32 || phy.Grade != "F" || phy.Passed || phy.Remarks != "" || phy.Assessments[0].MarksObtained != nil {
		t.Errorf("physics: %+v", phy)
	}
	// Excused from all of it: no standing, rather than 0% (or NaN)
	if !art.Excused || art.Percentage != 0 || art.Grade != "" || art.TotalMarks != 0 || len(art.Assessments) != 1 || art.Remarks != "Medical leave" {
		t.Errorf("art: %+v", art)
	}
	// The pass mark is weighed as the score is: 90×80% + 10×40% = 76%, which
	// 90×60% + 10×100% = 64% falls short of. Unweighted, (8 + 40) / 110 = 43.6%
	// would have passed it.
	if bio.Percentage != 64 || bio.Passed || bio.Remarks != "Revise the quiz topics" || bio.RemarksAssessment != "Biology test 90" {
		t.Errorf("biology: %+v", bio)
	}
}

func TestSummarizeOverall(t *testing.T) {
	// Mathematics (2 credits) is out of 250 marks, Art (no credits set, so 1) out
	// of 20: the overall percentage weighs the subjects by credits, not by marks
	card := &StudentReportCardResponse{Subjects: []SubjectResultItem{
		{CourseName: "Mathematics", Credits: 2, MarksObtained: 225, TotalMarks: 250, Percentage: 90, GradePoint: 4},
		{CourseName: "Art", Credits: 0, MarksObtained: 9, TotalMarks: 20, Percentage: 45, GradePoint: 0},
	}}
	summarizeOverall(card)
	// (2×90 + 1×45) / 3 = 75%, where raw marks would give 234/270 = 86.7%
	if card.TotalMarks != 234 || card.MaxMarks != 270 || card.Percentage != 75 || card.OverallGrade != "B+" || card.GPA != 2.67 {
		t.Errorf("overall: %+v", card)
	}

	// A subject excused throughout is left out
	card = &StudentReportCardResponse{Subjects: []SubjectResultItem{
		{CourseName: "Mathematics", Credits: 2, MarksObtained: 225, TotalMarks: 250, Percentage: 90, GradePoint: 4},
		{CourseName: "Art", Credits: 1, Excused: true},
	}}
	summarizeOverall(card)
	if card.TotalMarks != 225 || card.MaxMarks != 250 || card.Percentage != 90 || card.GPA != 4 {
		t.Errorf("overall with an excused subject: %+v", card)
	}

	empty := &StudentReportCardResponse{}
	summarizeOverall(empty)
	if empty.Percentage != 0 || empty.OverallGrade != "" || empty.GPA != 0 {
		t.Errorf("empty report card: %+v", empty)
	}
}

func TestValidStatus(t *testing.T) {
	for status, want := range map[string]bool{"draft": true, "published": true, "completed": true, "": false, "archived": false} {
		if ValidStatus(status) != want {
			t.Errorf("ValidStatus(%q) = %v", status, !want)
		}
	}
}

func TestComputeMetrics(t *testing.T) {
	students := []RosterStudent{
		{MarksObtained: new(45.0), Grade: "A+"},
		{MarksObtained: new(30.0), Grade: "B"},
		{MarksObtained: new(15.0), Grade: "F"},
		{IsAbsent: true, Grade: GradeAbsent},
		{},
	}
	m := computeMetrics(students, 50, 20)
	if m.TotalStudents != 5 || m.Graded != 3 || m.Absent != 1 || m.Pending != 1 {
		t.Errorf("counts: %+v", m)
	}
	if *m.Average != 60 || *m.Highest != 90 || *m.Lowest != 30 || *m.PassingRate != 66.7 {
		t.Errorf("averages: avg %v high %v low %v pass %v", *m.Average, *m.Highest, *m.Lowest, *m.PassingRate)
	}
	if m.GradeDistribution["A+"] != 1 || m.GradeDistribution[GradeAbsent] != 0 {
		t.Errorf("distribution: %v", m.GradeDistribution)
	}

	empty := computeMetrics([]RosterStudent{{}}, 50, 20)
	if empty.Average != nil || empty.PassingRate != nil || empty.Pending != 1 {
		t.Errorf("ungraded metrics: %+v", empty)
	}
}

func TestDemoPercent(t *testing.T) {
	absent := 0
	for student := int64(1); student <= 200; student++ {
		for i := range demoAssessments {
			pct, sat := demoPercent(student, 3, student*10+int64(i), i)
			if !sat {
				absent++
				continue
			}
			if pct < 20 || pct > 99 {
				t.Fatalf("student %d scored %g%%", student, pct)
			}
			if again, _ := demoPercent(student, 3, student*10+int64(i), i); again != pct {
				t.Fatalf("demo marks are not deterministic")
			}
		}
	}
	if absent == 0 || absent > 80 {
		t.Errorf("%d absences in 800 sittings", absent)
	}
}

func TestSchoolDayBefore(t *testing.T) {
	monday := time.Date(2026, time.November, 23, 10, 0, 0, 0, time.UTC)
	for days, want := range map[int]string{0: "2026-11-23", 1: "2026-11-20", 2: "2026-11-20", 3: "2026-11-20", 4: "2026-11-19"} {
		if got := schoolDayBefore(monday, days).Format(dateLayout); got != want {
			t.Errorf("%d days before: got %s, want %s", days, got, want)
		}
	}
}
