-- +goose Up
-- When the SEC accepted the filing, read from the filing's own page. Empty for
-- filings saved before this column existed. Don't fill it from accepted_raw,
-- which can be hours off (docs/decisions, number 9).
ALTER TABLE filings ADD COLUMN accepted_at timestamptz;

-- +goose Down
ALTER TABLE filings DROP COLUMN accepted_at;
