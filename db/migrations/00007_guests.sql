-- +goose Up
CREATE TABLE reservation_guests (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    reservation_id uuid NOT NULL REFERENCES reservations,
    name varchar(100) NOT NULL CHECK (btrim(name) <> ''),
    kana varchar(100) NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX reservation_guests_reservation ON reservation_guests (reservation_id, id);

-- +goose Down
DROP TABLE reservation_guests;
