package scheduling

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/RahulKeyath/class-room-management-system/backend/internal/db"
)

// SummaryFilter is what the exam summary is read for: the viewer's UTC
// offset in minutes (east of UTC, as utc_offset_minutes), whose day "today"
// is, and a guardian's one ward (nil for all of them).
type SummaryFilter struct {
	OffsetMinutes int32
	WardID        *int64
}

// dayWindow is the viewer's local day around now, [dayStart, dayEnd), and
// the end of its week, seven local days from dayStart: [dayStart, weekEnd)
// is the board's "This week" window (the page's presetWindow("week")), so
// the figure and the list it leads to count the same sessions.
func dayWindow(now time.Time, offsetMinutes int32) (dayStart, dayEnd, weekEnd time.Time) {
	local := now.In(zoneOf(offsetMinutes))
	start := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, local.Location())
	return start.UTC(), start.AddDate(0, 0, 1).UTC(), start.AddDate(0, 0, 7).UTC()
}

// ExamSummary is the figures heading the exams page, each one aggregate
// query, never a count per booking:
//
//   - with exams.view, exams.book or exams.manage, the examination board's
//     (the institution's, or a booker's own bookings without exams.view):
//     what is still to end, today's sessions and the halls they hold, the
//     week ahead, drafts and completed ones;
//   - with exams.self alone (learners, guardians), the account's own: still
//     to end, today, the week ahead and completed.
//
// An account with a schedule of its own also gets its next exam (under way,
// or the next to start).
func (s *Service) ExamSummary(ctx context.Context, actor Actor, f SummaryFilter) (*ExamSummary, error) {
	d := DomainExams
	if !hasSchedule(actor, d) {
		return nil, forbidden("the exam summary needs the %s permission", d.grants().self)
	}
	if f.OffsetMinutes > maxOffsetMinutes || f.OffsetMinutes < -maxOffsetMinutes {
		return nil, invalid("offset must be between %d and %d minutes", -maxOffsetMinutes, maxOffsetMinutes)
	}
	ctx = scoped(ctx, actor)
	// A guardian's one ward narrows its own exams (and the next one)
	if _, err := s.wardsOf(ctx, actor, f.WardID); err != nil {
		return nil, err
	}
	now := stamp(s.now())
	dayStart, dayEnd, weekEnd := dayWindow(now, f.OffsetMinutes)
	out := &ExamSummary{}

	if canBrowse(actor, d) {
		params := db.GetExamBoardSummaryParams{
			InstitutionID: actor.InstitutionID,
			EventTypes:    d.Types(),
			NowAt:         pgTime(now),
			DayStart:      pgTime(dayStart),
			DayEnd:        pgTime(dayEnd),
			WeekEnd:       pgTime(weekEnd),
			AllDrafts:     canManage(actor, d),
			ActorUserID:   actor.UserID,
		}
		if !seesWholeBoard(actor, d) {
			params.CreatedByUserID = pgtype.Int8{Int64: actor.UserID, Valid: true}
		}
		row, err := s.q.GetExamBoardSummary(ctx, params)
		if err != nil {
			return nil, fmt.Errorf("failed to summarise the exam board: %w", err)
		}
		*out = ExamSummary{
			RoleScope: SummaryBoard, UpcomingCount: row.UpcomingCount, TodayCount: row.TodayCount,
			ThisWeekCount: row.ThisWeekCount, DraftCount: row.DraftCount, CompletedCount: row.CompletedCount,
			HallsBookedToday: row.HallsBookedToday,
		}
	} else {
		row, err := s.q.GetMyExamSummary(ctx, db.GetMyExamSummaryParams{
			InstitutionID: actor.InstitutionID,
			UserID:        actor.UserID,
			WardID:        pgOptInt8(f.WardID),
			EventTypes:    d.Types(),
			NowAt:         pgTime(now),
			DayStart:      pgTime(dayStart),
			DayEnd:        pgTime(dayEnd),
			WeekEnd:       pgTime(weekEnd),
		})
		if err != nil {
			return nil, fmt.Errorf("failed to summarise your exams: %w", err)
		}
		*out = ExamSummary{
			RoleScope: SummarySelf, UpcomingCount: row.UpcomingCount, TodayCount: row.TodayCount,
			ThisWeekCount: row.ThisWeekCount, CompletedCount: row.CompletedCount,
		}
	}

	// The next exam on the account's own schedule: the list's first page of one
	rows, err := s.q.ListMyScheduledEventsCursor(ctx, db.ListMyScheduledEventsCursorParams{
		InstitutionID: actor.InstitutionID,
		UserID:        actor.UserID,
		WardID:        pgOptInt8(f.WardID),
		FromAt:        pgTime(now),
		EventTypes:    d.Types(),
		Status:        StatusScheduled,
		PageLimit:     1,
	})
	if err != nil {
		return nil, fmt.Errorf("failed to find your next exam: %w", err)
	}
	if len(rows) == 1 {
		labels, err := labelsFor(ctx, s.q, actor.InstitutionID, []int64{rows[0].ID})
		if err != nil {
			return nil, err
		}
		next := buildItem(eventRow(rows[0]), labels[rows[0].ID], actor)
		out.NextExam = &next
	}
	return out, nil
}
