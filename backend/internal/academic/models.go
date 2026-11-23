package academic

// CreateTermRequest is the payload for creating an academic term.
type CreateTermRequest struct {
	Name      string `json:"name"`
	Code      string `json:"code"`
	StartDate string `json:"start_date"` // "YYYY-MM-DD"
	EndDate   string `json:"end_date"`   // "YYYY-MM-DD"
	IsCurrent bool   `json:"is_current"`
	Status    string `json:"status"`
}

// CreateGradeRequest is the payload for creating a grade level.
type CreateGradeRequest struct {
	Name        string `json:"name"`
	Code        string `json:"code"`
	LevelOrder  int32  `json:"level_order"`
	Curriculum  string `json:"curriculum"`
	Description string `json:"description"`
}

// CreateSectionRequest is the payload for creating a class section.
type CreateSectionRequest struct {
	AcademicTermID int32  `json:"academic_term_id"`
	GradeID        int32  `json:"grade_id"`
	Name           string `json:"name"`
	SectionName    string `json:"section_name"`
	RoomNumber     string `json:"room_number"`
	Capacity       int32  `json:"capacity"`
	TeacherID      *int64 `json:"teacher_id"`
	Status         string `json:"status"`
}

// UpdateGradeRequest is the payload for updating a grade level; every field is replaced.
type UpdateGradeRequest = CreateGradeRequest

// UpdateSectionRequest is the payload for updating a class section; every field is
// replaced, so a missing teacher_id unassigns the class teacher. The term and grade
// are fixed once a section exists.
type UpdateSectionRequest struct {
	SectionName string `json:"section_name"`
	RoomNumber  string `json:"room_number"`
	Capacity    int32  `json:"capacity"`
	TeacherID   *int64 `json:"teacher_id"`
	Status      string `json:"status"`
}

// TermResponse is an academic term as returned by the API.
type TermResponse struct {
	ID        int32  `json:"id"`
	Name      string `json:"name"`
	Code      string `json:"code"`
	StartDate string `json:"start_date"`
	EndDate   string `json:"end_date"`
	IsCurrent bool   `json:"is_current"`
	Status    string `json:"status"`
}

// GradeResponse is a grade level as returned by the API.
type GradeResponse struct {
	ID          int32  `json:"id"`
	Name        string `json:"name"`
	Code        string `json:"code"`
	LevelOrder  int32  `json:"level_order"`
	Curriculum  string `json:"curriculum"`
	Description string `json:"description"`
}

// SectionResponse is a class section as returned by the API.
type SectionResponse struct {
	ID             int64   `json:"id"`
	AcademicTermID int32   `json:"academic_term_id"`
	GradeID        int32   `json:"grade_id"`
	Name           string  `json:"name"`
	SectionName    string  `json:"section_name"`
	RoomNumber     string  `json:"room_number"`
	Capacity       int32   `json:"capacity"`
	Status         string  `json:"status"`
	GradeName      string  `json:"grade_name"`
	GradeCode      string  `json:"grade_code"`
	LevelOrder     int32   `json:"level_order"`
	TeacherID      *int64  `json:"teacher_id"`
	TeacherName    *string `json:"teacher_name"`
	TeacherEmail   *string `json:"teacher_email"`
	EnrolledCount  int64   `json:"enrolled_count"`
}

// TeacherResponse is a teacher who can be assigned to a section.
type TeacherResponse struct {
	ID       int64  `json:"id"`
	FullName string `json:"full_name"`
	Email    string `json:"email"`
	Title    string `json:"title"`
}

// GradeOverview is a grade level with its sections for the selected term.
type GradeOverview struct {
	GradeResponse
	Sections []SectionResponse `json:"sections"`
}

// AcademicOverviewResponse is the consolidated academic hierarchy of an institution.
type AcademicOverviewResponse struct {
	CurrentTerm  *TermResponse   `json:"current_term"`
	SelectedTerm *TermResponse   `json:"selected_term"`
	Terms        []TermResponse  `json:"terms"`
	Grades       []GradeOverview `json:"grades"`
}
