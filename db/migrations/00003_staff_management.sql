-- +goose Up
ALTER TABLE staff ADD COLUMN must_change boolean NOT NULL DEFAULT false;
CREATE TABLE staff_history (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    actor_id bigint NOT NULL REFERENCES staff,
    subject_id bigint NOT NULL REFERENCES staff,
    action text NOT NULL,
    changed_at timestamptz NOT NULL DEFAULT now()
);

-- +goose Down
DROP TABLE staff_history;
ALTER TABLE staff DROP COLUMN must_change;
