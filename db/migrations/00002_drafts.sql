-- +goose Up
CREATE SEQUENCE reservation_numbers;
CREATE TABLE reservations (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    facility_id integer NOT NULL DEFAULT 1 CHECK (facility_id = 1),
    reservation_no text NOT NULL DEFAULT ('R-' || nextval('reservation_numbers')),
    UNIQUE (facility_id, reservation_no),
    state text NOT NULL DEFAULT 'draft' CHECK (state = 'draft'),
    version integer NOT NULL DEFAULT 1,
    booker_name varchar(100) NOT NULL,
    booker_kana varchar(100) NOT NULL,
    phone text NOT NULL,
    email text NOT NULL,
    check_in date,
    check_out date,
    CHECK (check_out > check_in),
    adults integer CHECK (adults >= 0),
    children integer CHECK (children >= 0),
    notes varchar(2000) NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now()
);
ALTER SEQUENCE reservation_numbers OWNED BY reservations.reservation_no;
CREATE INDEX reservations_created ON reservations (created_at DESC, id);

CREATE TABLE reservation_history (
    reservation_id uuid REFERENCES reservations,
    version integer NOT NULL,
    staff_id bigint NOT NULL REFERENCES staff,
    reason text NOT NULL,
    before_data jsonb,
    after_data jsonb NOT NULL,
    changed_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (reservation_id, version)
);

-- +goose Down
DROP TABLE reservation_history;
DROP TABLE reservations;
