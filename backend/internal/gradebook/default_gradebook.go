package gradebook

// demoDomains are the institutions whose sections get demo assessments and marks.
var demoDomains = []string{"northgate.edu", "beacon.edu"}

// demoCourseCodes are the catalog courses (see staff's default courses) assessed in the demo.
var demoCourseCodes = []string{"MATH", "ENG", "PHY", "CHEM"}

// demoAssessment is an assessment set in every demo section and course, held
// on the last school day at least DaysAgo days before the seed runs.
type demoAssessment struct {
	Title   string
	Kind    AssessmentType
	Total   float64
	Passing float64
	Weight  float64
	DaysAgo int
}

// demoAssessments give each demo course a term so far: two unit tests, a
// midterm and a final assessment, weighted to 100.
var demoAssessments = []demoAssessment{
	{Title: "Unit Test 1", Kind: TypeQuiz, Total: 25, Passing: 10, Weight: 15, DaysAgo: 120},
	{Title: "Midterm Exam", Kind: TypeMidterm, Total: 100, Passing: 40, Weight: 30, DaysAgo: 75},
	{Title: "Unit Test 2", Kind: TypeQuiz, Total: 25, Passing: 10, Weight: 15, DaysAgo: 40},
	{Title: "Final Assessment", Kind: TypeFinal, Total: 100, Passing: 40, Weight: 40, DaysAgo: 10},
}

// demoRemarks is the teacher's remark seeded for each grade.
var demoRemarks = map[string]string{
	"A+":        "Outstanding work",
	"A":         "Excellent grasp of concepts",
	"B+":        "Very good effort",
	"B":         "Good, keep practising",
	"C":         "Needs more consistent revision",
	"F":         "Requires remedial support",
	GradeAbsent: "Absent on the day",
}
