-- +goose Up
-- A stay vacated by checkout or an in-stay move leaves its room waiting for cleaning until staff confirm it.
ALTER TABLE room_periods
    ADD COLUMN vacated_at timestamptz,
    ADD COLUMN cleaned_by bigint REFERENCES staff,
    ADD COLUMN cleaned_at timestamptz,
    ADD CONSTRAINT room_periods_vacated_stay CHECK (vacated_at IS NULL OR (kind = 'stay' AND released_at IS NOT NULL)),
    ADD CONSTRAINT room_periods_cleaned_pair CHECK ((cleaned_at IS NULL) = (cleaned_by IS NULL)),
    ADD CONSTRAINT room_periods_cleaned_after_vacated CHECK (cleaned_at IS NULL OR vacated_at IS NOT NULL);
CREATE INDEX room_periods_waiting_cleaning ON room_periods (room_id) WHERE vacated_at IS NOT NULL AND cleaned_at IS NULL;

-- +goose Down
DROP INDEX room_periods_waiting_cleaning;
ALTER TABLE room_periods DROP COLUMN cleaned_at, DROP COLUMN cleaned_by, DROP COLUMN vacated_at;
