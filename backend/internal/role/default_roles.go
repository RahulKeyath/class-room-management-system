package role

import "github.com/RahulKeyath/class-room-management-system/backend/internal/rbac"

// DefaultRoleDefinition defines the structure for initial institutional roles.
type DefaultRoleDefinition struct {
	Name        string
	Slug        string
	Department  string
	Description string
	Status      string
	IsSystem    bool
	Color       string
	IconName    string
	Permissions []string
}

// DefaultInitialRoles contains canonical initial roles to seed for each
// institution. Their grants decide what each role may do (see package rbac);
// migration 00021 brought the roles of institutions registered before it to
// the same grants. An institution may change them, and seeding never re-applies
// them to a role that exists.
var DefaultInitialRoles = []DefaultRoleDefinition{
	{
		Name:        "Administrator",
		Slug:        "admin",
		Department:  "Administration",
		Description: "Full administrative oversight with authority over academic records, personnel, and institutional settings.",
		Status:      "active",
		IsSystem:    true,
		Color:       "indigo",
		IconName:    "ShieldCheck",
		Permissions: rbac.Strings(
			rbac.AttendanceView, rbac.AttendanceMark, rbac.AttendanceEdit, rbac.AttendanceExport,
			rbac.AcademicsView, rbac.AcademicsManage, rbac.AcademicsCourses, rbac.AcademicsGrades,
			rbac.GradebookOversight,
			rbac.AcademicsTimetableSelf, rbac.AcademicsTimetable, rbac.AcademicsTimetableManage,
			rbac.SyllabusView, rbac.SyllabusDeliver, rbac.SyllabusManage,
			rbac.StudentsView, rbac.StudentsEdit, rbac.StudentsGuardians,
			rbac.StaffView, rbac.StaffEdit,
			rbac.AnnouncementsRead, rbac.AnnouncementsManage,
			rbac.SchedulingSelf, rbac.SchedulingView, rbac.SchedulingManage,
			rbac.ExamsSelf, rbac.ExamsView, rbac.ExamsManage,
			rbac.HomeworkSelf, rbac.HomeworkView, rbac.HomeworkManage,
			rbac.StaffAttendanceSelf, rbac.StaffAttendanceView, rbac.StaffAttendanceMark,
			rbac.StaffAttendanceManage, rbac.StaffAttendanceExport,
			rbac.SystemRoles, rbac.SystemUsers, rbac.SystemAudit,
		),
	},
	{
		Name:        "Faculty",
		Slug:        "teacher",
		Department:  "Academics",
		Description: "Teaching instructors, professors, and department heads responsible for classroom delivery and grading.",
		Status:      "active",
		IsSystem:    true,
		Color:       "violet",
		IconName:    "Users",
		// Attendance, grading and syllabus delivery reach only the sections they teach
		Permissions: rbac.Strings(
			rbac.AttendanceView, rbac.AttendanceMark, rbac.AttendanceExport,
			rbac.AcademicsView, rbac.AcademicsGrades,
			rbac.AcademicsTimetableSelf, rbac.AcademicsTimetable,
			rbac.SyllabusDeliver,
			rbac.StudentsView,
			rbac.AnnouncementsRead, rbac.AnnouncementsSend,
			rbac.SchedulingSelf, rbac.SchedulingView, rbac.SchedulingBook,
			rbac.ExamsSelf, rbac.ExamsView, rbac.ExamsBook,
			rbac.HomeworkSelf, rbac.HomeworkView, rbac.HomeworkTeach,
			rbac.StaffAttendanceSelf,
		),
	},
	{
		Name:        "Student",
		Slug:        "student",
		Department:  "Student Affairs",
		Description: "Enrolled scholars with read access to personal timetables, submitted grades, and attendance track records.",
		Status:      "active",
		IsSystem:    true,
		Color:       "emerald",
		IconName:    "GraduationCap",
		Permissions: rbac.Strings(
			rbac.AttendanceSelf, rbac.GradebookSelf, rbac.AcademicsTimetableSelf, rbac.SyllabusSelf,
			rbac.AnnouncementsRead, rbac.SchedulingSelf, rbac.ExamsSelf,
			rbac.HomeworkSelf, rbac.HomeworkSubmit,
		),
	},
	{
		Name:        "Staff",
		Slug:        "staff",
		Department:  "Operations",
		Description: "Operational, clerical, and registrar personnel managing student records, admissions, and campus services.",
		Status:      "active",
		IsSystem:    true,
		Color:       "sky",
		IconName:    "Briefcase",
		Permissions: rbac.Strings(
			rbac.AttendanceView, rbac.AttendanceEdit, rbac.AttendanceExport,
			rbac.AcademicsView, rbac.AcademicsCourses,
			rbac.AcademicsTimetable, rbac.AcademicsTimetableManage,
			rbac.GradebookOversight,
			rbac.SyllabusView,
			rbac.StudentsView, rbac.StudentsEdit, rbac.StudentsGuardians,
			rbac.StaffView, rbac.StaffEdit,
			rbac.AnnouncementsRead, rbac.AnnouncementsManage,
			rbac.SchedulingView, rbac.SchedulingManage,
			rbac.ExamsView, rbac.ExamsManage,
			rbac.HomeworkView, rbac.HomeworkManage,
			rbac.StaffAttendanceSelf, rbac.StaffAttendanceView, rbac.StaffAttendanceMark, rbac.StaffAttendanceExport,
		),
	},
	{
		Name:        "Parent",
		Slug:        "parent",
		Department:  "Student Affairs",
		Description: "Parents and sponsors accessing academic performance, attendance alerts, and institutional announcements.",
		Status:      "active",
		IsSystem:    true,
		Color:       "amber",
		IconName:    "HeartHandshake",
		// The same self-service grants as a student's: the account's linked
		// wards decide whose. Guardians read their wards' homework, never hand it in.
		Permissions: rbac.Strings(
			rbac.AttendanceSelf, rbac.GradebookSelf, rbac.AcademicsTimetableSelf, rbac.SyllabusSelf,
			rbac.AnnouncementsRead, rbac.SchedulingSelf, rbac.ExamsSelf,
			rbac.HomeworkSelf,
		),
	},
	{
		Name:        "Exam Coordinator",
		Slug:        "exam_coordinator",
		Department:  "Academics",
		Description: "Specialized faculty overseeing exam hall logistics, invigilation duty rosters, and final report cards.",
		Status:      "active",
		IsSystem:    false,
		Color:       "rose",
		IconName:    "Award",
		Permissions: rbac.Strings(
			rbac.AttendanceView, rbac.AcademicsView, rbac.AcademicsGrades, rbac.GradebookOversight,
			rbac.AcademicsTimetableSelf, rbac.AcademicsTimetable, rbac.StudentsView,
			rbac.AnnouncementsRead, rbac.AnnouncementsManage,
			rbac.SchedulingView, rbac.SchedulingManage,
			rbac.ExamsView, rbac.ExamsManage,
			rbac.HomeworkView,
			rbac.StaffAttendanceSelf,
		),
	},
}

// DefaultPermissionsFor returns the grants a default role is seeded with, as
// a set: what an account of a freshly registered institution's role holds.
// Nil for a slug that is not a default role.
func DefaultPermissionsFor(slug string) rbac.Set {
	for _, dr := range DefaultInitialRoles {
		if dr.Slug == slug {
			return rbac.NewSet(dr.Permissions...)
		}
	}
	return nil
}
