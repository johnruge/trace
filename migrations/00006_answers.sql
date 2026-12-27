-- +goose Up
-- problem: why a run failed, in words for the person who asked.
-- follows: the run this one is a follow-up to.
ALTER TABLE runs ADD COLUMN problem text,
    ADD COLUMN follows bigint REFERENCES runs (id);

-- What a run found. Like evidence, the app can't change or delete it.
CREATE TABLE answers (
    run_id   bigint PRIMARY KEY REFERENCES runs (id),
    body     json NOT NULL,
    saved_at timestamptz NOT NULL DEFAULT now()
);
GRANT SELECT, INSERT ON answers TO trace_app;

-- +goose Down
DROP TABLE answers;
ALTER TABLE runs DROP COLUMN follows, DROP COLUMN problem;
