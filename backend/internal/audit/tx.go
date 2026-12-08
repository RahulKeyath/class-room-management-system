package audit

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/RahulKeyath/class-room-management-system/backend/internal/db"
)

// LogTx records ev with q, which must be bound to the transaction of the
// change ev describes (q := s.q.WithTx(tx)), before it commits. The event
// then commits with the change or not at all: a rolled-back change leaves no
// trace, and a committed one is never missing from the trail. An error means
// the event was not written, and the caller must roll back.
//
// The actor and the request's details are read from ctx (see Event).
func LogTx(ctx context.Context, q *db.Queries, ev Event) error {
	ev = enrich(ctx, ev)
	if err := q.InsertAuditLog(ctx, db.InsertAuditLogParams{
		InstitutionID:   ev.InstitutionID,
		Category:        ev.Category,
		Action:          ev.Action,
		Outcome:         ev.Outcome,
		Severity:        ev.Severity,
		ActorUserID:     optionalInt8(ev.ActorUserID),
		ActorRoleID:     optionalInt4(ev.ActorRoleID),
		ActorRoleSlug:   ev.ActorRoleSlug,
		ActorIdentifier: ev.ActorIdentifier,
		ResourceType:    ev.ResourceType,
		ResourceID:      ev.ResourceID,
		ResourceLabel:   ev.ResourceLabel,
		Summary:         ev.Summary,
		Changes:         BoundedJSON(ev.Changes, MaxPayloadBytes),
		Metadata:        BoundedJSON(ev.Metadata, MaxPayloadBytes),
		RequestID:       ev.RequestID,
		IpAddress:       ev.IPAddress,
		UserAgent:       ev.UserAgent,
	}); err != nil {
		return fmt.Errorf("failed to record audit event %s: %w", ev.Action, err)
	}
	return nil
}

func optionalInt8(v *int64) pgtype.Int8 {
	if v == nil || *v <= 0 {
		return pgtype.Int8{}
	}
	return pgtype.Int8{Int64: *v, Valid: true}
}

func optionalInt4(v *int32) pgtype.Int4 {
	if v == nil || *v <= 0 {
		return pgtype.Int4{}
	}
	return pgtype.Int4{Int32: *v, Valid: true}
}
