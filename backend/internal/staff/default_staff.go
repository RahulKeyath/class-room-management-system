package staff

import (
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/RahulKeyath/class-room-management-system/backend/internal/db"
)

// defaultCourseDepartment is the department the seeded course catalog belongs to;
// role seeding creates it.
const defaultCourseDepartment = "Academics"

// defaultCourse is a subject seeded into the catalog of an institution without any courses.
type defaultCourse struct {
	Name        string
	Code        string
	Description string
	Credits     float64
}

var defaultCourses = []defaultCourse{
	{Name: "Mathematics", Code: "MATH", Description: "Algebra, geometry, trigonometry and statistics.", Credits: 1.5},
	{Name: "Physics", Code: "PHY", Description: "Mechanics, electricity, optics and modern physics.", Credits: 1.0},
	{Name: "Chemistry", Code: "CHEM", Description: "Physical, organic and inorganic chemistry.", Credits: 1.0},
	{Name: "English", Code: "ENG", Description: "Language, literature and composition.", Credits: 1.0},
	{Name: "Computer Science", Code: "CS", Description: "Programming, algorithms and computational thinking.", Credits: 1.0},
}

// demoStaff links each institution's demo teacher and staff accounts (see auth's
// demo personas) to staff profiles.
var demoStaff = []db.SeedDemoStaffProfilesParams{
	{
		LocalPart:        "j.carter",
		Role:             roleTeacher,
		EmployeeID:       "EMP-T-0001",
		Designation:      "Senior Faculty",
		Qualification:    "M.Sc. Mathematics, B.Ed.",
		Specialization:   "Mathematics & Physics",
		DepartmentName:   "Academics",
		JoiningDate:      pgtype.Date{Time: time.Date(2018, time.June, 1, 0, 0, 0, 0, time.UTC), Valid: true},
		EmploymentType:   "full_time",
		Phone:            "+91 98450 11223",
		EmergencyContact: "+91 98450 33445",
		Address:          "4 Maple Court, Sector 9",
	},
	{
		LocalPart:        "d.wilson",
		Role:             roleStaff,
		EmployeeID:       "EMP-S-0001",
		Designation:      "Senior Registrar",
		Qualification:    "MBA, Education Management",
		Specialization:   "Campus Operations",
		DepartmentName:   "Operations",
		JoiningDate:      pgtype.Date{Time: time.Date(2016, time.April, 11, 0, 0, 0, 0, time.UTC), Valid: true},
		EmploymentType:   "full_time",
		Phone:            "+91 98450 55667",
		EmergencyContact: "+91 98450 77889",
		Address:          "21 Riverside Towers, Sector 3",
	},
}

// demoAssignments gives the demo teacher Mathematics and Physics in Grade 10,
// Section A of the current term when that section exists.
var demoAssignments = db.SeedDemoCourseAssignmentsParams{
	LocalPart:      "j.carter",
	CourseCodes:    []string{"MATH", "PHY"},
	GradeCode:      "G10",
	SectionName:    "A",
	PeriodsPerWeek: 5,
}
