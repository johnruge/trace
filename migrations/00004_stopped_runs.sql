-- +goose Up
-- A person can stop a run. That isn't a failure, so it gets its own status.
ALTER TABLE runs DROP CONSTRAINT runs_status_check,
    ADD CONSTRAINT runs_status_check CHECK (status IN ('queued', 'running', 'done', 'failed', 'stopped'));

-- +goose Down
UPDATE runs SET status = 'failed' WHERE status = 'stopped';
ALTER TABLE runs DROP CONSTRAINT runs_status_check,
    ADD CONSTRAINT runs_status_check CHECK (status IN ('queued', 'running', 'done', 'failed'));
