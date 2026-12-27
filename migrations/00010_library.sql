-- +goose Up
-- Lists from the SEC, trimmed to what Trace uses: all companies, one company's
-- filings, one company's figures. These are copies that get refreshed, not
-- evidence, so unlike filings they may be replaced.
CREATE TABLE sec_lists (
    name       text PRIMARY KEY, -- companies, filings/<cik> or figures/<cik>
    body       bytea NOT NULL,
    checked_at timestamptz NOT NULL DEFAULT now()
);

-- What visitors' questions made Trace download each day, for the whole site.
CREATE TABLE fetch_budget (
    day      date PRIMARY KEY,
    requests bigint NOT NULL DEFAULT 0,
    bytes    bigint NOT NULL DEFAULT 0
);

GRANT SELECT, INSERT, UPDATE ON sec_lists, fetch_budget TO trace_app;

-- +goose Down
DROP TABLE fetch_budget, sec_lists;
