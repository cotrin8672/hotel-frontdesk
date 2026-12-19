-- +goose Up
CREATE TABLE staff (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    login_id text NOT NULL UNIQUE CHECK (login_id ~ '^[a-zA-Z0-9_.-]{1,64}$'),
    password_hash text NOT NULL,
    role text NOT NULL CHECK (role IN ('admin', 'staff')),
    active boolean NOT NULL DEFAULT true,
    auth_version bigint NOT NULL DEFAULT 1
);

CREATE TABLE sessions (
    token text PRIMARY KEY,
    data bytea NOT NULL,
    expiry timestamptz NOT NULL
);
CREATE INDEX sessions_expiry ON sessions (expiry);

-- +goose Down
DROP TABLE sessions;
DROP TABLE staff;
