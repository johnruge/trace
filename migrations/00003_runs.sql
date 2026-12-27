-- +goose Up
-- One question for the agent to work on. This table is also the job queue.
CREATE TABLE runs (
    id          bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    question    text NOT NULL,
    status      text NOT NULL DEFAULT 'queued' CHECK (status IN ('queued', 'running', 'done', 'failed')),
    -- Goes up each time a worker takes the run, so a worker that lost it can tell.
    tries       int NOT NULL DEFAULT 0,
    -- While running: if this passes, the worker is taken to be dead.
    lease_until timestamptz,
    created_at  timestamptz NOT NULL DEFAULT now(),
    finished_at timestamptz
);

-- What each finished step returned, so that a run can carry on after a crash.
CREATE TABLE run_steps (
    id       bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    run_id   bigint NOT NULL REFERENCES runs (id),
    name     text NOT NULL,
    -- json, not jsonb, which would refuse some text and rewrite numbers.
    result   json NOT NULL,
    saved_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (run_id, name)
);

GRANT SELECT, INSERT, UPDATE ON runs TO trace_app;
-- Like evidence, a saved step can't be changed or deleted by the app.
GRANT SELECT, INSERT ON run_steps TO trace_app;

-- +goose Down
DROP TABLE run_steps, runs;
