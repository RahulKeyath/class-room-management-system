// Package rbac is the permission vocabulary of the API: the typed permission
// IDs every route and service checks, the catalog they are seeded into the
// permissions table from, and the set type a signed-in account's grants are
// held in. It imports nothing of the application, so the auth, httpx, role
// and domain packages can all share it without import cycles.
//
// Authorization is by permission, never by role slug: a role is only a named
// bundle of these permissions, which an institution may edit or create anew.
package rbac

import (
	"slices"
	"sort"
)

// Permission is the ID of a capability, as stored in permissions.id.
type Permission string

// Attendance
const (
	// AttendanceSelf is a learner's own (or a guardian's ward's) attendance history.
	AttendanceSelf Permission = "attendance.self"
	// AttendanceView is class rosters and figures: assigned sections, unless AttendanceEdit.
	AttendanceView Permission = "attendance.view"
	// AttendanceMark is taking attendance: assigned sections, unless AttendanceEdit.
	AttendanceMark Permission = "attendance.mark"
	// AttendanceEdit is school-wide oversight: any section, past records, at-risk analytics.
	AttendanceEdit Permission = "attendance.edit"
	// AttendanceExport is downloading attendance summaries.
	AttendanceExport Permission = "attendance.export"
)

// Academics, gradebook and timetable
const (
	// AcademicsView is reading terms, grades, sections and teachers.
	AcademicsView Permission = "academics.view"
	// AcademicsManage is changing terms, grades and sections.
	AcademicsManage Permission = "academics.manage"
	// AcademicsCourses is the course catalog and faculty course assignments.
	AcademicsCourses Permission = "academics.courses"
	// AcademicsGrades is assessments and marks: assigned courses, unless GradebookOversight.
	AcademicsGrades Permission = "academics.grades"
	// GradebookOversight is the whole school's gradebook and analytics.
	GradebookOversight Permission = "gradebook.oversight"
	// GradebookSelf is a learner's own (or a guardian's ward's) released results.
	GradebookSelf Permission = "gradebook.self"
	// AcademicsTimetableSelf is the account's own teaching, class or ward timetable.
	AcademicsTimetableSelf Permission = "academics.timetable_self"
	// AcademicsTimetable is reading any section's, teacher's or day's timetable.
	AcademicsTimetable Permission = "academics.timetable"
	// AcademicsTimetableManage is changing periods and slots.
	AcademicsTimetableManage Permission = "academics.timetable_manage"
)

// Syllabus
const (
	// SyllabusSelf is a learner's own (or a guardian's ward's) syllabus progress.
	SyllabusSelf Permission = "syllabus.self"
	// SyllabusView is curriculum blueprints and every section's progress.
	SyllabusView Permission = "syllabus.view"
	// SyllabusDeliver is recording progress in the sections the account teaches.
	SyllabusDeliver Permission = "syllabus.deliver"
	// SyllabusManage is authoring blueprints and recording progress in any section.
	SyllabusManage Permission = "syllabus.manage"
)

// Students and staff
const (
	// StudentsView is the student directory.
	StudentsView Permission = "students.view"
	// StudentsEdit is enrolling students and updating their profiles.
	StudentsEdit Permission = "students.edit"
	// StudentsGuardians is linking guardians to students.
	StudentsGuardians Permission = "students.guardians"
	// StaffView is the staff directory.
	StaffView Permission = "staff.view"
	// StaffEdit is onboarding and updating staff, and assigning them unprivileged roles.
	StaffEdit Permission = "staff.edit"
)

// Announcements
const (
	// AnnouncementsRead is receiving announcements and notifications.
	AnnouncementsRead Permission = "announcements.read"
	// AnnouncementsSend is broadcasting to the sections and students the account teaches.
	AnnouncementsSend Permission = "announcements.send"
	// AnnouncementsManage is broadcasting to any audience, pinning, scheduling,
	// and changing anyone's broadcasts.
	AnnouncementsManage Permission = "announcements.manage"
)

// Scheduling: campus events and the venues every booking is made in
const (
	// SchedulingSelf is the account's own (or its wards') campus events, and
	// the duties assigned to it.
	SchedulingSelf Permission = "scheduling.self"
	// SchedulingView is the institution's event calendar and venue availability.
	SchedulingView Permission = "scheduling.view"
	// SchedulingBook is booking campus events for the sections and students
	// the account teaches, and changing its own event bookings.
	SchedulingBook Permission = "scheduling.book"
	// SchedulingManage is managing venues, booking events for any audience,
	// assigning coordinators and changing anyone's event bookings.
	SchedulingManage Permission = "scheduling.manage"
)

// Examinations: tests and exams, booked into the same venues as events
const (
	// ExamsSelf is the account's own (or its wards') tests and exams, and the
	// invigilation duties assigned to it.
	ExamsSelf Permission = "exams.self"
	// ExamsView is the institution's examination board and hall availability.
	ExamsView Permission = "exams.view"
	// ExamsBook is scheduling tests and exams for the sections and students
	// the account teaches, and changing or deleting its own exam bookings.
	ExamsBook Permission = "exams.book"
	// ExamsManage is scheduling tests and exams for any audience, assigning
	// invigilators and changing or deleting anyone's exam bookings.
	ExamsManage Permission = "exams.manage"
)

// Homework and learning resources
const (
	// HomeworkSelf is the homework set for the account (or its wards), with
	// its feedback and marks, and the resources shared with it: read only.
	HomeworkSelf Permission = "homework.self"
	// HomeworkSubmit is handing in the account's own work, as a learner.
	HomeworkSubmit Permission = "homework.submit"
	// HomeworkView is the institution's homework board and resource library.
	HomeworkView Permission = "homework.view"
	// HomeworkTeach is setting homework and sharing resources with the
	// sections and students the account teaches, and grading the work
	// handed in to its own assignments.
	HomeworkTeach Permission = "homework.teach"
	// HomeworkManage is setting homework and sharing resources with any
	// audience, and changing, grading or deleting anyone's.
	HomeworkManage Permission = "homework.manage"
)

// Staff attendance, leave and substitute coverage
const (
	// StaffAttendanceSelf is the account's own staff attendance and leave:
	// its log, checking in and out when the institution allows it, applying
	// for and cancelling its own leave, and the substitute duties given to it.
	StaffAttendanceSelf Permission = "staff_attendance.self"
	// StaffAttendanceView is the institution's daily staff registers, trends,
	// leave requests and substitute coverage rosters.
	StaffAttendanceView Permission = "staff_attendance.view"
	// StaffAttendanceMark is marking the daily staff register and assigning
	// substitutes to the classes of absent teachers.
	StaffAttendanceMark Permission = "staff_attendance.mark"
	// StaffAttendanceManage is deciding leave requests, the attendance policy
	// and leave types, and overriding any register or coverage entry.
	StaffAttendanceManage Permission = "staff_attendance.manage"
	// StaffAttendanceExport is downloading staff attendance reports.
	StaffAttendanceExport Permission = "staff_attendance.export"
)

// System
const (
	// SystemRoles is managing roles, their grants and departments.
	SystemRoles Permission = "system.roles"
	// SystemUsers is provisioning accounts and changing their roles.
	SystemUsers Permission = "system.users"
	// SystemAudit is reading audit logs.
	SystemAudit Permission = "system.audit"
)

// MaxIDLen is the length of permissions.id (VARCHAR(50)).
const MaxIDLen = 50

// Definition describes one permission of the catalog.
type Definition struct {
	ID          Permission
	Name        string
	Description string
	Category    string
}

// Catalog is every permission there is, in the order the role editor lists
// them. It is seeded into the permissions table at startup (and by migration
// 00021), so the IDs enforced here and those stored can never drift apart.
var Catalog = []Definition{
	// Attendance
	{AttendanceSelf, "My Attendance History", "See your own attendance record, or your linked ward's.", "Attendance"},
	{AttendanceView, "View Attendance Records", "Inspect class attendance rolls, statistics and trends for the sections you are assigned.", "Attendance"},
	{AttendanceMark, "Mark & Submit Attendance", "Take daily or period attendance for the sections you are assigned.", "Attendance"},
	{AttendanceEdit, "Attendance Oversight", "Mark or override attendance in any section, and see school-wide at-risk analytics.", "Attendance"},
	{AttendanceExport, "Export Attendance Reports", "Download CSV, Excel and PDF attendance summaries.", "Attendance"},

	// Academics
	{AcademicsView, "View Academic Structure", "See academic terms, grades, sections and teachers.", "Academics"},
	{AcademicsManage, "Manage Academic Structure", "Create, update and delete terms, grades and sections, and set the current term.", "Academics"},
	{AcademicsCourses, "Course & Assignment Management", "Manage the course catalog and assign faculty to courses.", "Academics"},
	{AcademicsGrades, "Grading & Marks Entry", "Set assessments and enter marks for the courses you teach.", "Academics"},
	{GradebookOversight, "Gradebook Oversight", "School-wide results and analytics, and managing and publishing any assessment.", "Academics"},
	{GradebookSelf, "My Results", "See your own released results and report card, or your linked ward's.", "Academics"},
	{AcademicsTimetableSelf, "My Timetable", "See your own teaching or class timetable, or your linked ward's.", "Academics"},
	{AcademicsTimetable, "View Timetables", "See any section's, teacher's or day's timetable and the bell schedule.", "Academics"},
	{AcademicsTimetableManage, "Timetable & Room Scheduling", "Create, change and delete periods and timetable slots, and check clashes.", "Academics"},

	// Syllabus
	{SyllabusSelf, "My Syllabus Progress", "Follow your own syllabus progress, or your linked ward's.", "Syllabus"},
	{SyllabusView, "Syllabus Oversight", "See curriculum blueprints and every section's progress through them.", "Syllabus"},
	{SyllabusDeliver, "Record Syllabus Progress", "Mark topics and chapters covered in the sections you teach.", "Syllabus"},
	{SyllabusManage, "Curriculum Authoring", "Author, reorder, copy and delete curriculum blueprints, and record progress in any section.", "Syllabus"},

	// Students
	{StudentsView, "View Student Roster", "Access student records, enrollments and guardians.", "Students"},
	{StudentsEdit, "Manage Student Profiles", "Enroll new students, update their details and move them between sections.", "Students"},
	{StudentsGuardians, "Guardian Management", "Link guardians to students and manage their contacts.", "Students"},

	// Staff
	{StaffView, "View Staff Directory", "See staff profiles, workload and teaching assignments.", "Staff"},
	{StaffEdit, "Manage Staff", "Onboard and update staff, and give them roles without system privileges.", "Staff"},

	// Announcements
	{AnnouncementsRead, "Read Announcements & Notifications", "Receive and view targeted institutional announcements and notifications.", "Announcements"},
	{AnnouncementsSend, "Send Targeted Announcements", "Broadcast announcements to students and parents in the sections you teach.", "Announcements"},
	{AnnouncementsManage, "Manage Institutional Broadcasts", "Publish, schedule, pin, edit and archive school-wide, grade, section, role and individual announcements.", "Announcements"},

	// Scheduling (migration 00028 names them as below)
	{SchedulingSelf, "My Campus Events Schedule", "See upcoming campus events scheduled for you, your classes or your wards, and duties assigned to you.", "Scheduling"},
	{SchedulingView, "View Event Calendar & Campus Venues", "Browse the institution's campus event calendar and inspect classroom and area availability.", "Scheduling"},
	{SchedulingBook, "Schedule Campus Events", "Schedule campus events for sections and students you teach in available classrooms or areas.", "Scheduling"},
	{SchedulingManage, "Manage Campus Venues & Events", "Create and manage classrooms, exam halls and areas, book school-wide events, assign coordinators and modify any event booking.", "Scheduling"},

	// Examinations
	{ExamsSelf, "My Exam Schedule", "View tests and examinations scheduled for you, your taught classes, or your wards, and invigilation duties assigned to you.", "Examinations"},
	{ExamsView, "View Examination Board & Hall Availability", "Browse the institution's test and examination schedule board and inspect classroom and exam hall availability.", "Examinations"},
	{ExamsBook, "Schedule & Manage Own Tests & Exams", "Schedule tests and exams for taught sections and students in available classrooms or halls, and modify or delete own exam bookings.", "Examinations"},
	{ExamsManage, "Manage All Examinations", "Schedule tests and exams for any audience, assign invigilators, and edit, cancel, or delete any examination booking.", "Examinations"},

	// Homework & Resources
	{HomeworkSelf, "My Homework & Resources", "See homework set for you or your linked ward, its feedback and marks, and the learning resources shared with you.", "Homework & Resources"},
	{HomeworkSubmit, "Submit Homework & Assignments", "Hand in your own homework and assignments, with files, links or a written response.", "Homework & Resources"},
	{HomeworkView, "View Homework & Submissions", "Browse the institution's homework board and learning resource library.", "Homework & Resources"},
	{HomeworkTeach, "Manage Course Homework & Resources", "Set homework and share resources with the sections and students you teach, and review and grade their submissions.", "Homework & Resources"},
	{HomeworkManage, "Manage All Homework & Resources", "Set homework and share resources with any grade, section or student, and change, grade or delete anyone's.", "Homework & Resources"},

	// Staff Attendance
	{StaffAttendanceSelf, "My Staff Attendance & Leave", "View your own staff attendance log, check in and out when the institution allows it, apply for and cancel your own leave, and see the substitute duties assigned to you.", "Staff Attendance"},
	{StaffAttendanceView, "View Staff Attendance", "Inspect daily staff registers, attendance trends, leave requests and substitute coverage rosters.", "Staff Attendance"},
	{StaffAttendanceMark, "Mark Staff Attendance & Coverages", "Mark and update the daily staff attendance register, and assign substitute teachers to uncovered classes.", "Staff Attendance"},
	{StaffAttendanceManage, "Manage Staff Leaves & Policies", "Approve and reject leave requests, configure work hours, grace periods and self check-in, manage leave types, and override any register or coverage entry.", "Staff Attendance"},
	{StaffAttendanceExport, "Export Staff Attendance Reports", "Download CSV staff attendance summaries.", "Staff Attendance"},

	// System
	{SystemRoles, "Roles & Access Control", "Create and edit institutional roles, their permissions and departments.", "System"},
	{SystemUsers, "User Account Provisioning", "Create user logins, change user roles and revoke sessions.", "System"},
	{SystemAudit, "Security Audit Logs", "Inspect detailed logs of user actions and sensitive overrides.", "System"},
}

// systemPrivileges are the permissions that administer access itself. A role
// holding any of them can only be handed out by someone who may manage roles.
var systemPrivileges = []Permission{SystemRoles, SystemUsers, SystemAudit}

// SystemPrivileges returns the permissions that administer access itself.
func SystemPrivileges() []Permission { return slices.Clone(systemPrivileges) }

var known = func() map[Permission]bool {
	m := make(map[Permission]bool, len(Catalog))
	for _, d := range Catalog {
		m[d.ID] = true
	}
	return m
}()

// Known reports whether p is in the catalog.
func Known(p Permission) bool { return known[p] }

// Set is a role's permissions, for constant-time checks. The zero value (nil)
// is an empty set that grants nothing.
type Set map[Permission]struct{}

// NewSet builds a set from permission IDs, as they come from the database.
func NewSet(perms ...string) Set {
	s := make(Set, len(perms))
	for _, p := range perms {
		s[Permission(p)] = struct{}{}
	}
	return s
}

// Of builds a set from typed permissions.
func Of(perms ...Permission) Set {
	s := make(Set, len(perms))
	for _, p := range perms {
		s[p] = struct{}{}
	}
	return s
}

// Has reports whether the set grants p.
func (s Set) Has(p Permission) bool {
	_, ok := s[p]
	return ok
}

// HasAny reports whether the set grants at least one of perms.
func (s Set) HasAny(perms ...Permission) bool {
	for _, p := range perms {
		if s.Has(p) {
			return true
		}
	}
	return false
}

// HasAll reports whether the set grants every one of perms (true for none).
func (s Set) HasAll(perms ...Permission) bool {
	for _, p := range perms {
		if !s.Has(p) {
			return false
		}
	}
	return true
}

// Slice is the set's IDs, sorted, never nil: what a JSON response lists.
func (s Set) Slice() []string {
	out := make([]string, 0, len(s))
	for p := range s {
		out = append(out, string(p))
	}
	sort.Strings(out)
	return out
}

// Strings converts typed permissions to their IDs.
func Strings(perms ...Permission) []string {
	out := make([]string, len(perms))
	for i, p := range perms {
		out[i] = string(p)
	}
	return out
}

// MayAssign reports whether an account granted actor may give an account a
// role granting target, or take one away from it. Roles that administer
// access itself are guarded, so no one can hand out (or strip) more control
// over access than they hold:
//
//   - a role granting system.roles takes system.roles to assign;
//   - a role granting system.users or system.audit takes system.roles or
//     system.users;
//   - any other role is assignable by whoever may assign roles at all.
func MayAssign(actor, target Set) bool {
	switch {
	case target.Has(SystemRoles):
		return actor.Has(SystemRoles)
	case target.HasAny(SystemUsers, SystemAudit):
		return actor.HasAny(SystemRoles, SystemUsers)
	default:
		return true
	}
}
