package announcements

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/RahulKeyath/class-room-management-system/backend/internal/db"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/tenant"
)

// ListNotifications is a page of the actor's feed: what is addressed to it
// and live now, optionally published within [From, To]; pinned first, then
// newest, or newest first with SortRecent.
func (s *Service) ListNotifications(ctx context.Context, actor Actor, f NotificationFilter) (*NotificationPage, error) {
	sort := f.Sort
	if sort == "" {
		sort = SortPinned
	}
	if !slices.Contains(Sorts, sort) {
		return nil, invalid("sort must be one of %s", strings.Join(Sorts, ", "))
	}
	for _, k := range f.Kinds {
		if !slices.Contains(Kinds, k) {
			return nil, invalid("kind must be one of %s", strings.Join(Kinds, ", "))
		}
	}
	if f.Category != "" && !slices.Contains(Categories, f.Category) {
		return nil, invalid("category must be one of %s", strings.Join(Categories, ", "))
	}
	search, err := likePattern(f.Search)
	if err != nil {
		return nil, err
	}
	from, to, err := dateRange(f.From, f.To)
	if err != nil {
		return nil, err
	}
	recent := sort == SortRecent
	var after *feedCursor
	if f.Cursor != "" {
		var c feedCursor
		if err := decodeCursor(f.Cursor, &c); err != nil {
			return nil, err
		}
		if c.Recent != recent {
			return nil, invalid("cursor is for another sort")
		}
		after = &c
	}
	var at pgtype.Timestamptz
	if after != nil {
		t, err := cursorTime(after.At)
		if err != nil {
			return nil, err
		}
		at = pgTime(t)
	}
	limit := clampLimit(f.Limit)
	kinds := f.Kinds
	if kinds == nil {
		kinds = []string{}
	}
	ctx = scoped(ctx, actor)

	// One more than a page, to know whether there is another
	var rows []db.ListMyNotificationsCursorRow
	if recent {
		params := db.ListMyRecentNotificationsCursorParams{
			InstitutionID: actor.InstitutionID,
			UserID:        actor.UserID,
			UnreadOnly:    f.UnreadOnly,
			Kinds:         kinds,
			Category:      f.Category,
			Search:        search,
			FromAt:        from,
			ToAt:          to,
			PageLimit:     int32(limit + 1),
		}
		if after != nil {
			params.HasCursor, params.BeforePublishAt, params.BeforeID = true, at, after.ID
		}
		recentRows, err := s.q.ListMyRecentNotificationsCursor(ctx, params)
		if err != nil {
			return nil, fmt.Errorf("failed to list notifications: %w", err)
		}
		rows = make([]db.ListMyNotificationsCursorRow, len(recentRows))
		for i, r := range recentRows {
			rows[i] = db.ListMyNotificationsCursorRow(r)
		}
	} else {
		params := db.ListMyNotificationsCursorParams{
			InstitutionID: actor.InstitutionID,
			UserID:        actor.UserID,
			UnreadOnly:    f.UnreadOnly,
			Kinds:         kinds,
			Category:      f.Category,
			Search:        search,
			FromAt:        from,
			ToAt:          to,
			PageLimit:     int32(limit + 1),
		}
		if after != nil {
			params.HasCursor, params.BeforePinned, params.BeforePublishAt, params.BeforeID = true, after.Pinned, at, after.ID
		}
		if rows, err = s.q.ListMyNotificationsCursor(ctx, params); err != nil {
			return nil, fmt.Errorf("failed to list notifications: %w", err)
		}
	}

	page := &NotificationPage{Items: make([]NotificationItem, 0, min(len(rows), limit))}
	if len(rows) > limit {
		rows, page.HasMore = rows[:limit], true
	}
	for _, r := range rows {
		page.Items = append(page.Items, buildNotificationItem(r))
	}
	if page.HasMore {
		last := rows[len(rows)-1]
		c := feedCursor{At: formatTime(last.PublishAt), ID: last.ID, Recent: recent}
		if !recent {
			c.Pinned = last.Pinned
		}
		page.NextCursor = encodeCursor(c)
	}
	return page, nil
}

// buildNotificationItem is a feed row as the API sends it, in either order
// (the two feeds' rows are the same columns).
func buildNotificationItem(r db.ListMyNotificationsCursorRow) NotificationItem {
	return NotificationItem{
		ID:             r.ID,
		Kind:           r.Kind,
		Category:       r.Category,
		Priority:       r.Priority,
		Title:          r.Title,
		Body:           r.Body,
		AudienceType:   r.AudienceType,
		RecipientGroup: r.RecipientGroup,
		Pinned:         r.Pinned,
		PublishAt:      formatTime(r.PublishAt),
		ExpiresAt:      formatOptTime(r.ExpiresAt),
		LinkPath:       r.LinkPath,
		AuthorName:     r.AuthorName,
		IsRead:         r.IsRead,
		ReadAt:         formatOptTime(r.ReadAt),
	}
}

// UnreadCount is the bell's figure: the actor's live, unread items, counted
// up to UnreadCap, and the newest one's publish_at.
func (s *Service) UnreadCount(ctx context.Context, actor Actor) (*UnreadCountResponse, error) {
	row, err := s.q.CountUnreadNotifications(scoped(ctx, actor), db.CountUnreadNotificationsParams{
		InstitutionID: actor.InstitutionID, UserID: actor.UserID,
	})
	if err != nil {
		return nil, fmt.Errorf("failed to count unread notifications: %w", err)
	}
	resp := &UnreadCountResponse{Count: row.Unread, Capped: row.Unread >= UnreadCap}
	if row.Unread > 0 {
		resp.LatestUnreadAt = formatOptTime(row.LatestUnreadAt)
	}
	return resp, nil
}

// MarkRead records that the actor opened an item, ending any unread
// override of it.
func (s *Service) MarkRead(ctx context.Context, actor Actor, id int64) error {
	return s.updateReceipt(ctx, actor, id, func(q *db.Queries) error {
		return q.UpsertNotificationRead(ctx, db.UpsertNotificationReadParams{
			AnnouncementID: id, UserID: actor.UserID, InstitutionID: actor.InstitutionID,
		})
	})
}

// MarkUnread marks an item unread again, whether the actor opened it or its
// watermark covers it, until it is opened or marked read in bulk again.
func (s *Service) MarkUnread(ctx context.Context, actor Actor, id int64) error {
	return s.updateReceipt(ctx, actor, id, func(q *db.Queries) error {
		return q.UpsertNotificationUnread(ctx, db.UpsertNotificationUnreadParams{
			AnnouncementID: id, UserID: actor.UserID, InstitutionID: actor.InstitutionID,
		})
	})
}

// updateReceipt writes the actor's receipt for an item it may see now, and
// only then: one it may not see (another's, another institution's, not live)
// reads as not found, so ids cannot be probed and nothing is written.
func (s *Service) updateReceipt(ctx context.Context, actor Actor, id int64, write func(*db.Queries) error) error {
	return tenant.WithTenantTx(ctx, s.pool, actor.InstitutionID, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		visible, err := q.CheckNotificationVisible(ctx, db.CheckNotificationVisibleParams{
			InstitutionID: actor.InstitutionID, UserID: actor.UserID, AnnouncementID: id,
		})
		if err != nil {
			return fmt.Errorf("failed to check notification: %w", err)
		}
		if !visible {
			return ErrNotFound
		}
		if err := write(q); err != nil {
			return fmt.Errorf("failed to save receipt: %w", err)
		}
		return nil
	})
}

// MarkAllRead marks read every item published up to upTo (now when nil or
// later): the actor's watermark, which only ever moves forward, and the end
// of its unread overrides up to the same cutoff, in one transaction.
func (s *Service) MarkAllRead(ctx context.Context, actor Actor, upTo *time.Time) (*MarkReadAllResponse, error) {
	at := stamp(s.now())
	if upTo != nil && upTo.Before(at) {
		at = upTo.UTC()
	}
	var before pgtype.Timestamptz
	err := tenant.WithTenantTx(ctx, s.pool, actor.InstitutionID, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		var err error
		if before, err = q.UpsertReadWatermark(ctx, db.UpsertReadWatermarkParams{
			InstitutionID: actor.InstitutionID, UserID: actor.UserID, ReadAllBefore: pgTime(at),
		}); err != nil {
			return err
		}
		return q.ClearMarkedUnreadUpTo(ctx, db.ClearMarkedUnreadUpToParams{
			InstitutionID: actor.InstitutionID, UserID: actor.UserID, UpTo: pgTime(at),
		})
	})
	if err != nil {
		return nil, fmt.Errorf("failed to mark notifications read: %w", err)
	}
	return &MarkReadAllResponse{ReadAllBefore: formatTime(before)}, nil
}
