-- +goose Up
ALTER TABLE reservations
    ADD COLUMN room_type varchar(100) NOT NULL DEFAULT '',
    ADD COLUMN arrival_time text NOT NULL DEFAULT '' CHECK (arrival_time = '' OR arrival_time ~ '^([01][0-9]|2[0-3]):[0-5][0-9]$'),
    ADD COLUMN parking text NOT NULL DEFAULT 'UNKNOWN' CHECK (parking IN ('UNKNOWN','YES','NO')),
    ADD COLUMN breakfast text NOT NULL DEFAULT 'UNKNOWN' CHECK (breakfast IN ('UNKNOWN','YES','NO')),
    ADD COLUMN dinner text NOT NULL DEFAULT 'UNKNOWN' CHECK (dinner IN ('UNKNOWN','YES','NO')),
    ADD COLUMN parking_count integer,
    ADD COLUMN breakfast_count integer,
    ADD COLUMN dinner_count integer,
    ADD COLUMN updated_at timestamptz NOT NULL DEFAULT now(),
    ADD CHECK (parking_count IS NULL OR (parking = 'YES' AND parking_count > 0)),
    ADD CHECK (breakfast_count IS NULL OR (breakfast = 'YES' AND breakfast_count > 0 AND breakfast_count <= adults::bigint + children)),
    ADD CHECK (dinner_count IS NULL OR (dinner = 'YES' AND dinner_count > 0 AND dinner_count <= adults::bigint + children));
UPDATE reservations SET updated_at = created_at;

-- +goose Down
ALTER TABLE reservations DROP COLUMN room_type, DROP COLUMN arrival_time,
    DROP COLUMN parking, DROP COLUMN breakfast, DROP COLUMN dinner,
    DROP COLUMN parking_count, DROP COLUMN breakfast_count, DROP COLUMN dinner_count,
    DROP COLUMN updated_at;
