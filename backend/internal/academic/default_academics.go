package academic

import (
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/RahulKeyath/class-room-management-system/backend/internal/db"
)

// defaultGradeCount is the number of grades (Grade 1 through Grade N) seeded for an institution.
const defaultGradeCount = 12

// defaultTerm is the academic term seeded for an institution without any terms.
var defaultTerm = db.SeedDefaultAcademicTermParams{
	Name:      "2026-2027 Academic Year",
	Code:      "AY-2026-27",
	StartDate: pgtype.Date{Time: time.Date(2026, time.June, 1, 0, 0, 0, 0, time.UTC), Valid: true},
	EndDate:   pgtype.Date{Time: time.Date(2027, time.May, 31, 0, 0, 0, 0, time.UTC), Valid: true},
}
