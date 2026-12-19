-- +goose Up
ALTER TABLE reservations DROP CONSTRAINT reservations_state_check;
ALTER TABLE reservations
    ADD CONSTRAINT reservations_state_check CHECK (state IN ('draft','confirmed','staying','completed','cancelled')),
    ADD COLUMN actual_check_in date,
    ADD COLUMN actual_check_out date,
    ADD CONSTRAINT reservations_actual_checkin_check CHECK (actual_check_in IS NULL OR state IN ('staying','completed')),
    ADD CONSTRAINT reservations_actual_checkout_check CHECK (actual_check_out IS NULL OR state = 'completed'),
    ADD CONSTRAINT reservations_actual_dates_check CHECK (actual_check_out IS NULL OR actual_check_out >= actual_check_in);
ALTER TABLE room_periods
    ADD COLUMN kind text NOT NULL DEFAULT 'block' CHECK (kind IN ('block','stay')),
    ADD COLUMN reservation_id uuid REFERENCES reservations,
    ADD CONSTRAINT room_periods_kind_ref CHECK ((kind = 'block' AND reservation_id IS NULL) OR (kind = 'stay' AND reservation_id IS NOT NULL));
CREATE UNIQUE INDEX room_periods_one_active_stay
    ON room_periods (reservation_id) WHERE kind = 'stay' AND released_at IS NULL;
CREATE INDEX reservations_state_dates ON reservations (state, check_in, reservation_no);

-- +goose Down
DROP INDEX reservations_state_dates;
DROP INDEX room_periods_one_active_stay;
ALTER TABLE room_periods DROP COLUMN reservation_id, DROP COLUMN kind;
ALTER TABLE reservations DROP CONSTRAINT reservations_actual_dates_check,
    DROP CONSTRAINT reservations_actual_checkout_check, DROP CONSTRAINT reservations_actual_checkin_check,
    DROP COLUMN actual_check_out, DROP COLUMN actual_check_in;
UPDATE reservations SET state='draft' WHERE state <> 'draft';
ALTER TABLE reservations DROP CONSTRAINT reservations_state_check;
ALTER TABLE reservations ADD CONSTRAINT reservations_state_check CHECK (state='draft');
