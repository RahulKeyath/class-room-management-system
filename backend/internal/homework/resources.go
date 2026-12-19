package homework

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/RahulKeyath/class-room-management-system/backend/internal/audit"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/db"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/rbac"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/tenant"
)

// ResourceStatuses lists every resource status.
var ResourceStatuses = []string{ResourceDraft, ResourcePublished, ResourceArchived}

// resourceDraft is a resource as it will be stored.
type resourceDraft struct {
	title, description, kind, audience, url, status string
	courseID, termID                                *int32
	targets                                         []TargetRef
	fileID                                          *int64
	pinned, notify                                  bool
}

func normalizeResource(in ResourceInput, status string) (resourceDraft, error) {
	var d resourceDraft
	var err error
	if d.title, err = cleanLine("title", in.Title, MaxTitleLen, true); err != nil {
		return d, err
	}
	if d.description, err = cleanText("description", in.Description, MaxDescriptionLen, false); err != nil {
		return d, err
	}
	d.kind = strings.TrimSpace(in.ResourceType)
	if d.kind == "" {
		d.kind = ResourceNotes
	}
	if !slices.Contains(ResourceTypes, d.kind) {
		return d, invalid("resource_type must be one of %s", oneOf(ResourceTypes))
	}
	if in.CourseID != nil && *in.CourseID <= 0 {
		return d, invalid("course_id must be positive")
	}
	if in.AcademicTermID != nil && *in.AcademicTermID <= 0 {
		return d, invalid("academic_term_id must be positive")
	}
	d.courseID, d.termID = in.CourseID, in.AcademicTermID
	d.audience = strings.TrimSpace(in.AudienceType)
	if d.targets, err = normalizeTargets(d.audience, in.Targets); err != nil {
		return d, err
	}
	if in.FileObjectID != nil {
		if *in.FileObjectID <= 0 {
			return d, invalid("file_object_id must be positive")
		}
		d.fileID = in.FileObjectID
	}
	if strings.TrimSpace(in.ExternalURL) != "" {
		if d.url, err = cleanURL("external_url", in.ExternalURL); err != nil {
			return d, err
		}
	}
	if d.fileID == nil && d.url == "" {
		return d, invalid("a resource needs a file or a link")
	}
	d.pinned, d.status = in.Pinned, status
	d.notify = in.NotifyRecipients == nil || *in.NotifyRecipients
	return d, nil
}

func resourceMetadata(d resourceDraft) map[string]any {
	types, ids := targetTypesAndIDs(d.targets)
	return map[string]any{
		"resource_type": d.kind, "course_id": d.courseID, "audience_type": d.audience, "target_types": types,
		"target_ids": ids, "has_file": d.fileID != nil, "has_link": d.url != "", "pinned": d.pinned, "status": d.status,
	}
}

// resourceCourse checks a resource's course, if it has one.
func resourceCourse(ctx context.Context, q *db.Queries, inst int32, id, kept *int32) (string, error) {
	if id == nil {
		return "", nil
	}
	return validateCourse(ctx, q, inst, *id, kept)
}

func writeResourceTargets(ctx context.Context, q *db.Queries, inst int32, id int64, targets []TargetRef) error {
	if err := q.DeleteResourceTargets(ctx, db.DeleteResourceTargetsParams{ResourceID: id, InstitutionID: inst}); err != nil {
		return fmt.Errorf("failed to clear targets: %w", err)
	}
	if len(targets) == 0 {
		return nil
	}
	types, ids := targetTypesAndIDs(targets)
	if err := q.InsertResourceTargetsBatch(ctx, db.InsertResourceTargetsBatchParams{
		ResourceID: id, InstitutionID: inst, TargetTypes: types, TargetIds: ids,
	}); err != nil {
		return fmt.Errorf("failed to save targets: %w", err)
	}
	return nil
}

// raiseResource tells a resource's audience of it, through the hook; with
// syncOnly it only brings an alert raised before in line with it.
func (s *Service) raiseResource(ctx context.Context, q *db.Queries, actor Actor, id int64, d resourceDraft, courseName string, syncOnly bool) error {
	if s.onResourcePublished == nil {
		return nil
	}
	return s.onResourcePublished(ctx, q, ResourceNotice{
		InstitutionID: actor.InstitutionID, ResourceID: id, ResourceType: d.kind, Title: d.title,
		CourseName: courseName, AudienceType: d.audience, Targets: d.targets, SyncOnly: syncOnly, By: actor.UserID,
	})
}

func (s *Service) withdrawResource(ctx context.Context, q *db.Queries, inst int32, id int64) error {
	if s.onResourceWithdrawn == nil {
		return nil
	}
	return s.onResourceWithdrawn(ctx, q, inst, id)
}

// CreateResource shares a learning resource (a file, a link, or both): as a
// draft (the default), or published to its audience, who are told of it
// unless notify_recipients is false. Only homework.manage shares with the
// whole school or whole grades; homework.teach alone shares with the
// sections and students its account teaches.
func (s *Service) CreateResource(ctx context.Context, actor Actor, in ResourceInput) (*ResourceItem, error) {
	if !canTeach(actor) {
		return nil, forbidden("sharing resources needs the %s permission", rbac.HomeworkTeach)
	}
	status := strings.TrimSpace(in.Status)
	if status == "" {
		status = ResourceDraft
	}
	if status != ResourceDraft && status != ResourcePublished {
		return nil, invalid("a new resource is a draft or published")
	}
	d, err := normalizeResource(in, status)
	if err != nil {
		return nil, err
	}
	var id int64
	err = tenant.WithTenantTx(ctx, s.pool, actor.InstitutionID, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		inst := actor.InstitutionID
		courseName, err := resourceCourse(ctx, q, inst, d.courseID, nil)
		if err != nil {
			return err
		}
		if d.termID != nil {
			if d.termID, err = resolveTerm(ctx, q, inst, d.termID, time.Time{}); err != nil {
				return err
			}
		}
		if err := validateTargets(ctx, q, actor, d.audience, d.targets, nil); err != nil {
			return err
		}
		var files []int64
		if d.fileID != nil {
			files = []int64{*d.fileID}
		}
		pending, err := claimFiles(ctx, q, actor, OwnerResource, 0, files)
		if err != nil {
			return err
		}
		id, err = q.CreateLearningResource(ctx, db.CreateLearningResourceParams{
			InstitutionID: inst, AcademicTermID: pgOptInt4(d.termID), CourseID: pgOptInt4(d.courseID),
			Title: d.title, Description: d.description, ResourceType: d.kind, AudienceType: d.audience,
			FileObjectID: pgOptInt8(d.fileID), ExternalUrl: d.url, Pinned: d.pinned, Status: d.status,
			CreatedByUserID: actor.UserID,
		})
		if err != nil {
			return fmt.Errorf("failed to create the resource: %w", err)
		}
		if err := writeResourceTargets(ctx, q, inst, id, d.targets); err != nil {
			return err
		}
		if err := attachFiles(ctx, q, inst, OwnerResource, id, pending); err != nil {
			return err
		}
		if d.status == ResourcePublished && d.notify {
			if err := s.raiseResource(ctx, q, actor, id, d, courseName, false); err != nil {
				return err
			}
		}
		return audit.LogTx(ctx, q, audit.Event{
			InstitutionID: inst,
			Category:      audit.CategoryHomework,
			Action:        "homework.resource.created",
			ResourceType:  "learning_resource",
			ResourceID:    audit.ID(id),
			ResourceLabel: d.title,
			Summary:       fmt.Sprintf("Shared %s %q (%s)", strings.ReplaceAll(d.kind, "_", " "), d.title, d.status),
			Metadata:      resourceMetadata(d),
		})
	})
	if err != nil {
		return nil, err
	}
	return s.resourceItem(ctx, actor, id)
}

// lockResource loads a resource for change, refusing one the actor may not
// change: not found when it cannot see it either, forbidden otherwise.
func (s *Service) lockResource(ctx context.Context, q *db.Queries, actor Actor, id int64) (db.GetLearningResourceForUpdateRow, error) {
	r, err := q.GetLearningResourceForUpdate(ctx, db.GetLearningResourceForUpdateParams{ID: id, InstitutionID: actor.InstitutionID})
	if errors.Is(err, pgx.ErrNoRows) {
		return r, ErrNotFound
	}
	if err != nil {
		return r, fmt.Errorf("failed to load the resource: %w", err)
	}
	if mayChange(actor, r.CreatedByUserID) {
		return r, nil
	}
	if r.Status == ResourceDraft || !seesWholeBoard(actor) && !isAuthor(actor, r.CreatedByUserID) {
		return r, ErrNotFound
	}
	return r, forbidden("only the resource's author or a homework manager can change it")
}

// UpdateResource replaces a resource's details. Its status changes with
// SetResourceStatus, except that a draft may be published by it. A published
// one edited with notify_recipients false keeps its alert in line quietly.
func (s *Service) UpdateResource(ctx context.Context, actor Actor, id int64, in ResourceInput) (*ResourceItem, error) {
	if !canTeach(actor) {
		return nil, forbidden("sharing resources needs the %s permission", rbac.HomeworkTeach)
	}
	var rel released
	err := tenant.WithTenantTx(ctx, s.pool, actor.InstitutionID, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		inst := actor.InstitutionID
		old, err := s.lockResource(ctx, q, actor, id)
		if err != nil {
			return err
		}
		status := strings.TrimSpace(in.Status)
		if status == "" {
			status = old.Status
		}
		if status != old.Status && !(old.Status == ResourceDraft && status == ResourcePublished) {
			return invalid("change a resource's status with the status endpoint")
		}
		d, err := normalizeResource(in, status)
		if err != nil {
			return err
		}
		kept := optInt4(old.CourseID)
		courseName, err := resourceCourse(ctx, q, inst, d.courseID, kept)
		if err != nil {
			return err
		}
		if d.termID != nil {
			if d.termID, err = resolveTerm(ctx, q, inst, d.termID, time.Time{}); err != nil {
				return err
			}
		}
		oldTargets, err := q.ListResourceTargets(ctx, db.ListResourceTargetsParams{ResourceID: id, InstitutionID: inst})
		if err != nil {
			return fmt.Errorf("failed to load targets: %w", err)
		}
		existing := map[string]bool{}
		for _, t := range oldTargets {
			existing[targetKey(TargetRef{Type: t.TargetType, ID: t.TargetID})] = true
		}
		if d.audience == AudienceSchool && old.AudienceType == AudienceSchool {
			// kept school-wide by its author: no new reach to check
		} else if err := validateTargets(ctx, q, actor, d.audience, d.targets, existing); err != nil {
			return err
		}
		var before, after []int64
		if old.FileObjectID.Valid {
			before = []int64{old.FileObjectID.Int64}
		}
		if d.fileID != nil {
			after = []int64{*d.fileID}
		}
		pending, err := claimFiles(ctx, q, actor, OwnerResource, id, after)
		if err != nil {
			return err
		}
		if err := q.UpdateLearningResource(ctx, db.UpdateLearningResourceParams{
			AcademicTermID: pgOptInt4(d.termID), CourseID: pgOptInt4(d.courseID), Title: d.title,
			Description: d.description, ResourceType: d.kind, AudienceType: d.audience,
			FileObjectID: pgOptInt8(d.fileID), ExternalUrl: d.url, Pinned: d.pinned, Status: d.status,
			ID: id, InstitutionID: inst,
		}); err != nil {
			return fmt.Errorf("failed to update the resource: %w", err)
		}
		if err := writeResourceTargets(ctx, q, inst, id, d.targets); err != nil {
			return err
		}
		if err := attachFiles(ctx, q, inst, OwnerResource, id, pending); err != nil {
			return err
		}
		if err := releaseFiles(ctx, q, inst, dropped(before, after), &rel); err != nil {
			return err
		}
		if d.status == ResourcePublished {
			switch {
			case d.notify:
				if err := s.raiseResource(ctx, q, actor, id, d, courseName, false); err != nil {
					return err
				}
			case old.Status == ResourcePublished:
				if err := s.raiseResource(ctx, q, actor, id, d, courseName, true); err != nil {
					return err
				}
			}
		}
		changes := map[string]any{}
		if old.Title != d.title {
			changes["title"] = map[string]any{"from": old.Title, "to": d.title}
		}
		if old.Status != d.status {
			changes["status"] = map[string]any{"from": old.Status, "to": d.status}
		}
		return audit.LogTx(ctx, q, audit.Event{
			InstitutionID: inst,
			Category:      audit.CategoryHomework,
			Action:        "homework.resource.updated",
			ResourceType:  "learning_resource",
			ResourceID:    audit.ID(id),
			ResourceLabel: d.title,
			Summary:       fmt.Sprintf("Updated resource %q (%s)", d.title, d.status),
			Changes:       changes,
			Metadata:      resourceMetadata(d),
		})
	})
	if err != nil {
		return nil, err
	}
	s.purge(ctx, rel)
	return s.resourceItem(ctx, actor, id)
}

// SetResourceStatus publishes, unpublishes or archives a resource, or pins
// or unpins it. Publishing tells its audience of it; leaving published
// withdraws the alert.
func (s *Service) SetResourceStatus(ctx context.Context, actor Actor, id int64, in ResourceStatusInput) (*ResourceItem, error) {
	if !canTeach(actor) {
		return nil, forbidden("sharing resources needs the %s permission", rbac.HomeworkTeach)
	}
	status := strings.TrimSpace(in.Status)
	if status != "" && !slices.Contains(ResourceStatuses, status) {
		return nil, invalid("status must be one of %s", oneOf(ResourceStatuses))
	}
	if status == "" && in.Pinned == nil {
		return nil, invalid("give a status, a pin, or both")
	}
	err := tenant.WithTenantTx(ctx, s.pool, actor.InstitutionID, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		inst := actor.InstitutionID
		old, err := s.lockResource(ctx, q, actor, id)
		if err != nil {
			return err
		}
		if status == "" {
			status = old.Status
		}
		r, err := q.GetLearningResourceByID(ctx, db.GetLearningResourceByIDParams{ID: id, InstitutionID: inst})
		if err != nil {
			return fmt.Errorf("failed to load the resource: %w", err)
		}
		pinned := r.Pinned
		if in.Pinned != nil {
			pinned = *in.Pinned
		}
		if status == old.Status && pinned == r.Pinned {
			return nil
		}
		if err := q.SetLearningResourceStatus(ctx, db.SetLearningResourceStatusParams{Status: status, Pinned: pinned, ID: id, InstitutionID: inst}); err != nil {
			return fmt.Errorf("failed to change the resource's status: %w", err)
		}
		switch {
		case status == ResourcePublished && old.Status != ResourcePublished:
			targets, err := q.ListResourceTargets(ctx, db.ListResourceTargetsParams{ResourceID: id, InstitutionID: inst})
			if err != nil {
				return fmt.Errorf("failed to load targets: %w", err)
			}
			d := resourceDraft{title: r.Title, kind: r.ResourceType, audience: r.AudienceType}
			for _, t := range targets {
				d.targets = append(d.targets, TargetRef{Type: t.TargetType, ID: t.TargetID})
			}
			if err := s.raiseResource(ctx, q, actor, id, d, r.CourseName, false); err != nil {
				return err
			}
		case status != ResourcePublished && old.Status == ResourcePublished:
			if err := s.withdrawResource(ctx, q, inst, id); err != nil {
				return err
			}
		}
		changes := map[string]any{}
		if status != old.Status {
			changes["status"] = map[string]any{"from": old.Status, "to": status}
		}
		if pinned != r.Pinned {
			changes["pinned"] = map[string]any{"from": r.Pinned, "to": pinned}
		}
		return audit.LogTx(ctx, q, audit.Event{
			InstitutionID: inst,
			Category:      audit.CategoryHomework,
			Action:        "homework.resource.status_changed",
			ResourceType:  "learning_resource",
			ResourceID:    audit.ID(id),
			ResourceLabel: r.Title,
			Summary:       fmt.Sprintf("Changed resource %q: %s%s", r.Title, status, map[bool]string{true: ", pinned", false: ""}[pinned]),
			Changes:       changes,
		})
	})
	if err != nil {
		return nil, err
	}
	return s.resourceItem(ctx, actor, id)
}

// DeleteResource deletes a resource, with its file, and withdraws its alert.
func (s *Service) DeleteResource(ctx context.Context, actor Actor, id int64) error {
	if !canTeach(actor) {
		return forbidden("sharing resources needs the %s permission", rbac.HomeworkTeach)
	}
	var rel released
	err := tenant.WithTenantTx(ctx, s.pool, actor.InstitutionID, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		inst := actor.InstitutionID
		old, err := s.lockResource(ctx, q, actor, id)
		if err != nil {
			return err
		}
		if err := s.withdrawResource(ctx, q, inst, id); err != nil {
			return err
		}
		n, err := q.DeleteLearningResource(ctx, db.DeleteLearningResourceParams{ID: id, InstitutionID: inst})
		if err != nil {
			return fmt.Errorf("failed to delete the resource: %w", err)
		}
		if n == 0 {
			return ErrNotFound
		}
		if old.FileObjectID.Valid {
			if err := releaseFiles(ctx, q, inst, []int64{old.FileObjectID.Int64}, &rel); err != nil {
				return err
			}
		}
		return audit.LogTx(ctx, q, audit.Event{
			InstitutionID: inst,
			Category:      audit.CategoryHomework,
			Action:        "homework.resource.deleted",
			Severity:      audit.SeverityWarning,
			ResourceType:  "learning_resource",
			ResourceID:    audit.ID(id),
			ResourceLabel: old.Title,
			Summary:       fmt.Sprintf("Deleted %s resource %q", old.Status, old.Title),
			Metadata:      map[string]any{"status": old.Status, "had_file": old.FileObjectID.Valid},
		})
	})
	if err != nil {
		return err
	}
	s.purge(ctx, rel)
	return nil
}

// ── Reading ────────────────────────────────────────────────────────

type resourceRow = db.GetLearningResourceByIDRow

func toResourceItem(actor Actor, r resourceRow) ResourceItem {
	it := ResourceItem{
		ID: r.ID, Title: r.Title, Description: r.Description, ResourceType: r.ResourceType,
		AudienceType: r.AudienceType, CourseID: optInt4(r.CourseID), CourseName: r.CourseName,
		AcademicTermID: optInt4(r.AcademicTermID), ExternalURL: r.ExternalUrl, Pinned: r.Pinned, Status: r.Status,
		CreatedByUserID: optInt8(r.CreatedByUserID), CreatedByName: r.CreatedByName,
		CreatedAt: formatTime(r.CreatedAt), UpdatedAt: formatTime(r.UpdatedAt), Targets: []TargetRef{},
		CanEdit: mayChange(actor, r.CreatedByUserID),
	}
	if r.FileObjectID.Valid {
		it.File = &FileRef{ID: r.FileObjectID.Int64, Name: r.FileName, MimeType: r.FileMimeType, ByteSize: r.FileByteSize}
	}
	return it
}

// resourceTargets fills in the board's resources' selectors, one query for the page.
func resourceTargets(ctx context.Context, q *db.Queries, inst int32, items []ResourceItem) error {
	if len(items) == 0 {
		return nil
	}
	ids := make([]int64, len(items))
	at := make(map[int64]int, len(items))
	for i, it := range items {
		ids[i], at[it.ID] = it.ID, i
	}
	rows, err := q.ListResourceTargetLabelsByIDs(ctx, db.ListResourceTargetLabelsByIDsParams{InstitutionID: inst, ResourceIds: ids})
	if err != nil {
		return fmt.Errorf("failed to load targets: %w", err)
	}
	for _, r := range rows {
		it := &items[at[r.ResourceID]]
		it.Targets = append(it.Targets, TargetRef{Type: r.TargetType, ID: r.TargetID, Label: r.Label})
	}
	return nil
}

func (s *Service) resourceItem(ctx context.Context, actor Actor, id int64) (*ResourceItem, error) {
	ctx = scoped(ctx, actor)
	r, err := s.q.GetLearningResourceByID(ctx, db.GetLearningResourceByIDParams{ID: id, InstitutionID: actor.InstitutionID})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("failed to load the resource: %w", err)
	}
	items := []ResourceItem{toResourceItem(actor, r)}
	if err := resourceTargets(ctx, s.q, actor.InstitutionID, items); err != nil {
		return nil, err
	}
	return &items[0], nil
}

// resourceCursor reads a library cursor.
func resourceCursor(raw string) (bool, time.Time, int64, error) {
	c, err := decodeCursor(raw)
	if err != nil {
		return false, time.Time{}, 0, err
	}
	t, err := c.time()
	if err != nil {
		return false, time.Time{}, 0, err
	}
	return c.Pinned, t, c.ID, nil
}

// ListResources is a page of the resource library, pinned first, then
// newest: with homework.view or manage the institution's, with
// homework.teach alone the actor's own.
func (s *Service) ListResources(ctx context.Context, actor Actor, f ResourceFilter) (*ResourcePage, error) {
	if !canBrowse(actor) {
		return nil, forbidden("the resource library needs the %s permission", rbac.HomeworkView)
	}
	if f.Status != "" && !slices.Contains(ResourceStatuses, f.Status) {
		return nil, invalid("status must be one of %s", oneOf(ResourceStatuses))
	}
	if f.ResourceType != "" && !slices.Contains(ResourceTypes, f.ResourceType) {
		return nil, invalid("resource_type must be one of %s", oneOf(ResourceTypes))
	}
	search, err := likePattern(f.Search)
	if err != nil {
		return nil, err
	}
	limit := clampLimit(f.Limit)
	p := db.ListResourcesCursorParams{
		InstitutionID: actor.InstitutionID, Status: f.Status, AllDrafts: canManage(actor), ActorUserID: actor.UserID,
		CourseID: pgOptInt4(f.CourseID), ResourceType: f.ResourceType, PinnedOnly: f.PinnedOnly, Search: search,
		PageLimit: int32(limit + 1),
	}
	if f.Mine || !seesWholeBoard(actor) {
		p.CreatedByUserID = pgtype.Int8{Int64: actor.UserID, Valid: true}
	}
	if f.Cursor != "" {
		pinned, t, id, err := resourceCursor(f.Cursor)
		if err != nil {
			return nil, err
		}
		p.HasCursor, p.AfterPinned, p.AfterCreatedAt, p.AfterID = true, pinned, pgTime(t), id
	}
	ctx = scoped(ctx, actor)
	rows, err := s.q.ListResourcesCursor(ctx, p)
	if err != nil {
		return nil, fmt.Errorf("failed to list resources: %w", err)
	}
	page := &ResourcePage{Items: []ResourceItem{}}
	if len(rows) > limit {
		rows, page.HasMore = rows[:limit], true
	}
	for _, r := range rows {
		page.Items = append(page.Items, toResourceItem(actor, resourceRow(r)))
	}
	if page.HasMore {
		last := rows[len(rows)-1]
		page.NextCursor = encodeCursor(pageCursor{At: formatTime(last.CreatedAt), Pinned: last.Pinned, ID: last.ID})
	}
	if err := resourceTargets(ctx, s.q, actor.InstitutionID, page.Items); err != nil {
		return nil, err
	}
	return page, nil
}

// ListMyResources is a page of the resources shared with a learner: the
// account's own, or a ward's (ward_id, else the first).
func (s *Service) ListMyResources(ctx context.Context, actor Actor, f ResourceFilter) (*ResourcePage, error) {
	if !hasHomework(actor) {
		return nil, forbidden("homework needs a homework permission")
	}
	if !readsAsLearner(actor) {
		return &ResourcePage{Items: []ResourceItem{}, Wards: []WardItem{}}, nil
	}
	if f.ResourceType != "" && !slices.Contains(ResourceTypes, f.ResourceType) {
		return nil, invalid("resource_type must be one of %s", oneOf(ResourceTypes))
	}
	search, err := likePattern(f.Search)
	if err != nil {
		return nil, err
	}
	limit := clampLimit(f.Limit)
	p := db.ListMyResourcesCursorParams{
		InstitutionID: actor.InstitutionID, CourseID: pgOptInt4(f.CourseID), ResourceType: f.ResourceType,
		Search: search, PageLimit: int32(limit + 1),
	}
	if f.Cursor != "" {
		pinned, t, id, err := resourceCursor(f.Cursor)
		if err != nil {
			return nil, err
		}
		p.HasCursor, p.AfterPinned, p.AfterCreatedAt, p.AfterID = true, pinned, pgTime(t), id
	}
	ctx = scoped(ctx, actor)
	scope, err := s.resolveLearner(ctx, s.q, actor, f.WardID)
	if err != nil {
		return nil, err
	}
	page := &ResourcePage{Items: []ResourceItem{}, Learner: scope.learner, Wards: scope.wards, WardID: scope.wardID}
	if scope.learner == nil {
		return page, nil
	}
	p.StudentID = scope.learner.StudentID
	rows, err := s.q.ListMyResourcesCursor(ctx, p)
	if err != nil {
		return nil, fmt.Errorf("failed to list your resources: %w", err)
	}
	if len(rows) > limit {
		rows, page.HasMore = rows[:limit], true
	}
	for _, r := range rows {
		page.Items = append(page.Items, toResourceItem(Actor{}, resourceRow(r)))
	}
	if page.HasMore {
		last := rows[len(rows)-1]
		page.NextCursor = encodeCursor(pageCursor{At: formatTime(last.CreatedAt), Pinned: last.Pinned, ID: last.ID})
	}
	return page, nil
}

// GetResource reads one resource: from the library, or as shared with the
// actor's learner. Anything else is not found.
func (s *Service) GetResource(ctx context.Context, actor Actor, id int64, wardID *int64) (*ResourceItem, error) {
	if !hasHomework(actor) {
		return nil, forbidden("homework needs a homework permission")
	}
	ctx = scoped(ctx, actor)
	inst := actor.InstitutionID
	r, err := s.q.GetLearningResourceByID(ctx, db.GetLearningResourceByIDParams{ID: id, InstitutionID: inst})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("failed to load the resource: %w", err)
	}
	if canBrowse(actor) && libraryVisible(actor, r.Status, r.CreatedByUserID) {
		items := []ResourceItem{toResourceItem(actor, r)}
		if err := resourceTargets(ctx, s.q, inst, items); err != nil {
			return nil, err
		}
		return &items[0], nil
	}
	if !readsAsLearner(actor) {
		return nil, ErrNotFound
	}
	scope, err := s.resolveLearner(ctx, s.q, actor, wardID)
	if err != nil {
		return nil, err
	}
	if scope.learner == nil {
		return nil, ErrNotFound
	}
	visible, err := resourceVisibleTo(ctx, s.q, inst, id, []int64{scope.learner.StudentID})
	if err != nil {
		return nil, err
	}
	if !visible {
		return nil, ErrNotFound
	}
	it := toResourceItem(Actor{}, r)
	return &it, nil
}

// libraryVisible reports whether the library shows the actor a resource:
// homework.manage everything; homework.view everything but others' drafts;
// homework.teach alone its own.
func libraryVisible(actor Actor, status string, author pgtype.Int8) bool {
	switch {
	case canManage(actor), isAuthor(actor, author):
		return true
	case status == ResourceDraft:
		return false
	default:
		return actor.Has(rbac.HomeworkView)
	}
}
