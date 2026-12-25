-- +goose Up
-- Rate nights use ISO weekdays (1=Monday) of the night stayed; ends_on is exclusive.
CREATE TABLE room_rates (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    room_type varchar(64) NOT NULL REFERENCES room_types(name),
    unit text NOT NULL CHECK (unit IN ('room', 'person')),
    amount integer NOT NULL CHECK (amount >= 0),
    child_amount integer CHECK (child_amount >= 0),
    weekdays integer[] NOT NULL DEFAULT '{1,2,3,4,5,6,7}'
        CHECK (cardinality(weekdays) BETWEEN 1 AND 7 AND weekdays <@ ARRAY[1,2,3,4,5,6,7]),
    starts_on date,
    ends_on date,
    created_by bigint NOT NULL REFERENCES staff,
    created_at timestamptz NOT NULL DEFAULT now(),
    removed_by bigint REFERENCES staff,
    removed_at timestamptz,
    CHECK ((starts_on IS NULL) = (ends_on IS NULL)),
    CHECK (starts_on < ends_on),
    CHECK ((removed_at IS NULL) = (removed_by IS NULL)),
    CHECK (child_amount IS NULL OR unit = 'person')
);

-- Initial payment methods; editable in the admin screen.
CREATE TABLE payment_methods (
    id bigint GENERATED ALWAYS AS IDENTITY UNIQUE,
    name varchar(40) PRIMARY KEY CHECK (btrim(name) <> ''),
    active boolean NOT NULL DEFAULT true,
    created_at timestamptz NOT NULL DEFAULT now()
);
INSERT INTO payment_methods (name) VALUES ('現金'), ('クレジット（端末）'), ('QR決済'), ('振込');

CREATE TABLE payments (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    reservation_id uuid NOT NULL REFERENCES reservations,
    amount integer NOT NULL CHECK (amount > 0),
    paid_on date NOT NULL,
    method varchar(40) NOT NULL REFERENCES payment_methods(name),
    reference varchar(100) NOT NULL DEFAULT '',
    created_by bigint NOT NULL REFERENCES staff,
    created_at timestamptz NOT NULL DEFAULT now(),
    confirmed_by bigint REFERENCES staff,
    confirmed_at timestamptz,
    voided_by bigint REFERENCES staff,
    voided_at timestamptz,
    void_reason varchar(200) NOT NULL DEFAULT '',
    CHECK ((confirmed_at IS NULL) = (confirmed_by IS NULL)),
    CHECK ((voided_at IS NULL) = (voided_by IS NULL))
);
CREATE INDEX payments_reservation_id_id ON payments (reservation_id, id);

ALTER TABLE reservations ADD COLUMN charge integer CHECK (charge >= 0);
ALTER TABLE reservations ADD COLUMN charge_override integer CHECK (charge_override >= 0);

-- +goose Down
LOCK TABLE payments, room_rates, reservations IN SHARE ROW EXCLUSIVE MODE;
-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM payments)
        OR EXISTS (SELECT 1 FROM room_rates)
        OR EXISTS (SELECT 1 FROM reservations WHERE charge IS NOT NULL OR charge_override IS NOT NULL) THEN
        RAISE EXCEPTION 'payments, room_rates or reservation charges exist; cannot roll back';
    END IF;
END $$;
-- +goose StatementEnd
DROP TABLE payments;
DROP TABLE payment_methods;
DROP TABLE room_rates;
ALTER TABLE reservations DROP COLUMN charge_override, DROP COLUMN charge;
