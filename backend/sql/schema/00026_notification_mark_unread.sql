-- +goose Up

-- An account may mark a notification unread again (package announcements),
-- even one its "mark all as read" watermark covers. A receipt either records
-- an opening (read_at set) or overrides the watermark as unread
-- (marked_unread); never both. Overrides are rare (a handful per account at
-- most), so the bell finds them from a partial index of its own rows.
ALTER TABLE notification_receipts
    ADD COLUMN IF NOT EXISTS marked_unread BOOLEAN NOT NULL DEFAULT FALSE;
ALTER TABLE notification_receipts
    ADD CONSTRAINT chk_notification_receipts_read_xor_unread
    CHECK (NOT (marked_unread AND read_at IS NOT NULL));
CREATE INDEX IF NOT EXISTS idx_notification_receipts_inst_user_unread
    ON notification_receipts (institution_id, user_id, announcement_id)
    WHERE marked_unread = TRUE;

-- +goose Down

DROP INDEX IF EXISTS idx_notification_receipts_inst_user_unread;
ALTER TABLE notification_receipts
    DROP CONSTRAINT IF EXISTS chk_notification_receipts_read_xor_unread;
ALTER TABLE notification_receipts
    DROP COLUMN IF EXISTS marked_unread;
