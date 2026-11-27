package syllabus

import (
	"context"
	"fmt"
	"hash/fnv"
	"math"
	"slices"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/RahulKeyath/class-room-management-system/backend/internal/db"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/tenant"
)

// SeedDemoSyllabus gives the demo institutions' current-term grades a
// curriculum for each demo course, and their active sections partial
// progress through it, returning how many records were created. Only
// (grade, course) pairs without a blueprint are seeded, and progress only
// with a new blueprint, so edits made since are never overwritten.
func (s *Service) SeedDemoSyllabus(ctx context.Context) (int64, error) {
	// Seeding spans institutions, so it runs outside row-level security
	return s.seedDemoSyllabus(tenant.System(ctx), demoDomains, nowFunc())
}

func (s *Service) seedDemoSyllabus(ctx context.Context, domains []string, now time.Time) (int64, error) {
	var created int64
	err := s.write(ctx, func(q *db.Queries) error {
		targets, err := q.ListDemoSyllabusTargets(ctx, db.ListDemoSyllabusTargetsParams{
			Domains: domains, CourseCodes: demoCourseCodes,
		})
		if err != nil {
			return fmt.Errorf("failed to list demo curriculum targets: %w", err)
		}
		for _, tg := range targets {
			units := demoCurriculum(tg.LevelOrder, tg.CourseCode)
			if len(units) == 0 {
				continue
			}
			n, err := seedBlueprint(ctx, q, tg, units, now)
			if err != nil {
				return err
			}
			created += n
		}
		return nil
	})
	return created, err
}

// seedBlueprint creates one course's demo blueprint for a grade and marks its
// sections' progress, returning how many records it created.
func seedBlueprint(ctx context.Context, q *db.Queries, tg db.ListDemoSyllabusTargetsRow, units []demoUnit, now time.Time) (int64, error) {
	admin := pgtype.Int8{Int64: tg.AdminID, Valid: tg.AdminID > 0}
	start, end := tg.StartDate.Time, tg.EndDate.Time

	total := 0
	for _, u := range units {
		total += len(u.Topics)
	}
	var created int64
	topicIDs := make([]int64, 0, total)
	position := 0
	for _, u := range units {
		unit, err := q.CreateSyllabusUnit(ctx, db.CreateSyllabusUnitParams{
			InstitutionID: tg.InstitutionID, AcademicTermID: tg.AcademicTermID, GradeID: tg.GradeID,
			CourseID: tg.CourseID, Title: u.Title, Description: u.Description, CreatedByUserID: admin,
		})
		if err != nil {
			return 0, fmt.Errorf("failed to seed demo chapter: %w", err)
		}
		params := db.SeedSyllabusTopicsParams{InstitutionID: tg.InstitutionID, UnitID: unit.ID}
		for i, topic := range u.Topics {
			params.Titles = append(params.Titles, topic.Title)
			params.Descriptions = append(params.Descriptions, "")
			params.SortOrders = append(params.SortOrders, int32(i+1))
			params.Periods = append(params.Periods, topic.Periods)
			// Target dates spread the plan evenly over the term
			target := schoolDayOnOrBefore(spread(start, end, position, total))
			if target.Before(start) {
				target = start
			}
			params.TargetDates = append(params.TargetDates, pgDate(target))
			position++
		}
		rows, err := q.SeedSyllabusTopics(ctx, params)
		if err != nil {
			return 0, fmt.Errorf("failed to seed demo topics: %w", err)
		}
		slices.SortFunc(rows, func(a, b db.SeedSyllabusTopicsRow) int { return int(a.SortOrder - b.SortOrder) })
		for _, r := range rows {
			topicIDs = append(topicIDs, r.ID)
		}
		created += 1 + int64(len(rows))
	}

	if !now.After(start) {
		return created, nil // the term has not begun: nothing is covered yet
	}
	sections, err := q.ListDemoSyllabusSections(ctx, db.ListDemoSyllabusSectionsParams{
		InstitutionID: tg.InstitutionID, AcademicTermID: tg.AcademicTermID, GradeID: tg.GradeID, CourseID: tg.CourseID,
	})
	if err != nil {
		return 0, fmt.Errorf("failed to list demo sections: %w", err)
	}
	elapsed := min(now.Sub(start).Hours()/end.Sub(start).Hours(), 1)
	for _, sec := range sections {
		covered := demoCovered(sec.SectionID, tg.CourseID, elapsed, len(topicIDs))
		if covered == 0 {
			continue
		}
		by := admin
		if sec.TeacherID > 0 {
			by = pgtype.Int8{Int64: sec.TeacherID, Valid: true}
		}
		params := db.SeedSyllabusProgressParams{
			InstitutionID: tg.InstitutionID, SectionID: sec.SectionID, CompletedByUserID: by,
			TopicIds: topicIDs[:covered],
		}
		// Covered in order, between the term's first week and yesterday
		from, to := start.AddDate(0, 0, 7), now.AddDate(0, 0, -1)
		if !to.After(from) {
			from, to = start, now
		}
		for k := range covered {
			day := schoolDayOnOrBefore(spread(from, to, k, covered))
			at := time.Date(day.Year(), day.Month(), day.Day(), 9+k%5, 15*(k%4), 0, 0, time.UTC)
			if at.After(now) {
				at = now
			}
			params.CompletedAt = append(params.CompletedAt, pgtype.Timestamptz{Time: at, Valid: true})
			remark := ""
			if k%3 == 1 {
				remark = demoRemarks[(k/3)%len(demoRemarks)]
			}
			params.Remarks = append(params.Remarks, remark)
		}
		n, err := q.SeedSyllabusProgress(ctx, params)
		if err != nil {
			return 0, fmt.Errorf("failed to seed demo progress: %w", err)
		}
		created += n
	}
	return created, nil
}

// demoCovered is how many of a course's topics a demo section has covered:
// about as much of the course as of the term has gone by, give or take a
// steady twelve points for the section and course, so sections differ.
func demoCovered(sectionID int64, courseID int32, elapsed float64, topics int) int {
	h := fnv.New64a()
	fmt.Fprintf(h, "%d/%d", sectionID, courseID)
	jitter := float64(h.Sum64()%25)/100 - 0.12
	share := min(max(elapsed+jitter, 0.1), 0.9)
	return int(math.Round(share * float64(topics)))
}

// spread is the i-th of n moments placed evenly between from and to.
func spread(from, to time.Time, i, n int) time.Time {
	step := to.Sub(from) / time.Duration(n+1)
	return from.Add(step * time.Duration(i+1))
}

// schoolDayOnOrBefore is t's date, moved back to Friday when it falls on a weekend.
func schoolDayOnOrBefore(t time.Time) time.Time {
	d := time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
	switch d.Weekday() {
	case time.Saturday:
		return d.AddDate(0, 0, -1)
	case time.Sunday:
		return d.AddDate(0, 0, -2)
	}
	return d
}
