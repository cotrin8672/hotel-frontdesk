-- +goose Up
CREATE TABLE reservation_rooms (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    reservation_id uuid NOT NULL REFERENCES reservations,
    room_type varchar(100) NOT NULL DEFAULT '',
    UNIQUE (reservation_id, id)
);
-- Every existing reservation was a single room.
INSERT INTO reservation_rooms (reservation_id, room_type) SELECT id, room_type FROM reservations ORDER BY created_at, id;

ALTER TABLE room_periods ADD COLUMN reservation_room_id bigint;
UPDATE room_periods p SET reservation_room_id = rr.id FROM reservation_rooms rr WHERE rr.reservation_id = p.reservation_id;
DROP INDEX room_periods_one_active_stay;
ALTER TABLE room_periods
    ADD CONSTRAINT room_periods_reservation_room FOREIGN KEY (reservation_id, reservation_room_id) REFERENCES reservation_rooms (reservation_id, id),
    ADD CONSTRAINT room_periods_stay_room CHECK ((kind = 'stay') = (reservation_room_id IS NOT NULL));
CREATE UNIQUE INDEX room_periods_one_active_stay ON room_periods (reservation_room_id) WHERE kind = 'stay' AND released_at IS NULL;

ALTER TABLE reservation_guests ADD COLUMN reservation_room_id bigint REFERENCES reservation_rooms;
UPDATE reservation_guests g SET reservation_room_id = rr.id FROM reservation_rooms rr WHERE rr.reservation_id = g.reservation_id;
ALTER TABLE reservation_guests ALTER COLUMN reservation_room_id SET NOT NULL, DROP COLUMN reservation_id;
CREATE INDEX reservation_guests_room ON reservation_guests (reservation_room_id, id);
ALTER TABLE reservations DROP COLUMN room_type;

-- +goose Down
-- Reservations with multiple rooms cannot be represented in the old schema, so stop without deleting them.
LOCK TABLE reservation_rooms IN SHARE ROW EXCLUSIVE MODE;
-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM reservation_rooms GROUP BY reservation_id HAVING count(*) > 1) THEN
        RAISE EXCEPTION 'reservation_rooms has reservations with multiple rooms; cannot roll back';
    END IF;
END $$;
-- +goose StatementEnd
ALTER TABLE reservations ADD COLUMN room_type varchar(100) NOT NULL DEFAULT '';
UPDATE reservations r SET room_type = rr.room_type FROM reservation_rooms rr
WHERE rr.reservation_id = r.id AND rr.id = (SELECT min(id) FROM reservation_rooms WHERE reservation_id = r.id);

ALTER TABLE reservation_guests ADD COLUMN reservation_id uuid REFERENCES reservations;
UPDATE reservation_guests g SET reservation_id = rr.reservation_id FROM reservation_rooms rr WHERE rr.id = g.reservation_room_id;
ALTER TABLE reservation_guests ALTER COLUMN reservation_id SET NOT NULL, DROP COLUMN reservation_room_id;
CREATE INDEX reservation_guests_reservation ON reservation_guests (reservation_id, id);

DROP INDEX room_periods_one_active_stay;
CREATE UNIQUE INDEX room_periods_one_active_stay ON room_periods (reservation_id) WHERE kind = 'stay' AND released_at IS NULL;
ALTER TABLE room_periods
    DROP CONSTRAINT room_periods_reservation_room,
    DROP CONSTRAINT room_periods_stay_room,
    DROP COLUMN reservation_room_id;
DROP TABLE reservation_rooms;
