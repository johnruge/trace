-- +goose Up
-- One row for each source we download from, so that every program using this
-- database shares one rate limit and one pause (docs/decisions, numbers 2 and 3).
CREATE TABLE fetch_limits (
    source       text PRIMARY KEY,
    -- The next request may be sent at this time.
    next_at      timestamptz NOT NULL,
    -- After the source refuses us, nothing is sent until this time.
    paused_until timestamptz NOT NULL DEFAULT '-infinity'
);

GRANT SELECT, INSERT, UPDATE ON fetch_limits TO trace_app;

-- +goose Down
DROP TABLE fetch_limits;
