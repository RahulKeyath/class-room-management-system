-- +goose Up

-- Notifications can no longer be dismissed (package announcements): an
-- account that could hide a notice could hide a school's important ones, or
-- a ward's absence alert from the guardian it is for. Read state stays: a
-- receipt per item opened, and the per-account watermark. Items dismissed
-- before come back into their feeds, read as they were.
ALTER TABLE notification_receipts DROP COLUMN IF EXISTS dismissed_at;

-- The broadcast studio filtered to a window of publish dates: a range of
-- one institution's broadcasts (never its automated alerts), whatever their
-- status
CREATE INDEX IF NOT EXISTS idx_announcements_inst_studio_pub
    ON announcements (institution_id, publish_at DESC, id DESC)
    WHERE kind = 'announcement';

-- +goose Down

DROP INDEX IF EXISTS idx_announcements_inst_studio_pub;
ALTER TABLE notification_receipts ADD COLUMN IF NOT EXISTS dismissed_at TIMESTAMPTZ;
