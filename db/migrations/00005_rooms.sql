-- +goose Up
CREATE EXTENSION IF NOT EXISTS btree_gist;

CREATE TABLE room_types (
    name varchar(64) PRIMARY KEY CHECK (btrim(name) <> '')
);
CREATE TABLE rooms (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    number varchar(32) NOT NULL UNIQUE CHECK (btrim(number) <> ''),
    floor varchar(16) NOT NULL,
    room_type varchar(64) NOT NULL REFERENCES room_types(name),
    capacity integer NOT NULL CHECK (capacity > 0),
    area numeric(8,2) CHECK (area > 0),
    beds varchar(120) NOT NULL,
    equipment varchar(500) NOT NULL,
    available_from date,
    available_until date,
    CHECK (available_from < available_until),
    created_by bigint REFERENCES staff,
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE TABLE room_periods (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    room_id bigint NOT NULL REFERENCES rooms,
    starts_on date NOT NULL,
    ends_on date NOT NULL CHECK (starts_on < ends_on),
    reason varchar(200) NOT NULL CHECK (btrim(reason) <> ''),
    created_by bigint NOT NULL REFERENCES staff,
    created_at timestamptz NOT NULL DEFAULT now(),
    released_by bigint REFERENCES staff,
    released_at timestamptz,
    CHECK ((released_at IS NULL) = (released_by IS NULL)),
    EXCLUDE USING gist (room_id WITH =, daterange(starts_on, ends_on, '[)') WITH &&)
        WHERE (released_at IS NULL)
);

-- +goose Down
DROP TABLE room_periods, rooms, room_types;
