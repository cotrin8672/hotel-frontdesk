-- +goose Up
-- Rooms removed after confirmation stay as rows because released stay assignments still reference them.
ALTER TABLE reservation_rooms ADD COLUMN removed_at timestamptz;

-- +goose Down
LOCK TABLE reservation_rooms IN SHARE ROW EXCLUSIVE MODE;
DELETE FROM reservation_rooms rr
WHERE rr.removed_at IS NOT NULL
  AND NOT EXISTS (SELECT 1 FROM room_periods p WHERE p.reservation_room_id = rr.id);
-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM reservation_rooms WHERE removed_at IS NOT NULL) THEN
        RAISE EXCEPTION 'reservation_rooms has removed rooms referenced by stay history; cannot roll back';
    END IF;
END $$;
-- +goose StatementEnd
ALTER TABLE reservation_rooms DROP COLUMN removed_at;
