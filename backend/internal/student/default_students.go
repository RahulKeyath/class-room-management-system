package student

import (
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/RahulKeyath/class-room-management-system/backend/internal/db"
)

// demoStudent links each institution's demo student account (see auth's demo
// personas) to a student profile in Grade 10, Section A of the current term
// when that section exists.
var demoStudent = db.SeedDemoStudentProfilesParams{
	LocalPart:        "a.sharma",
	AdmissionNumber:  "ADM-2026-0001",
	DateOfBirth:      pgtype.Date{Time: time.Date(2011, time.March, 14, 0, 0, 0, 0, time.UTC), Valid: true},
	Gender:           "male",
	BloodGroup:       "B+",
	EmergencyContact: "+91 98765 43210",
	Address:          "12 Lakeview Residency, Sector 5",
	GradeCode:        "G10",
	SectionName:      "A",
}

// demoGuardian links each institution's demo parent account to a guardian
// profile and makes them the demo student's primary guardian.
var demoGuardian = db.SeedDemoGuardianProfilesParams{
	LocalPart:    "m.sharma",
	Relationship: "mother",
	Occupation:   "Architect",
	Phone:        "+91 98765 43210",
	Address:      "12 Lakeview Residency, Sector 5",
}
