-- +goose Up
-- The tickers people used to look a company up, so that its saved filings can
-- still be found when the SEC's own list can't be reached.
ALTER TABLE companies ADD COLUMN tickers text[] NOT NULL DEFAULT '{}';

-- +goose Down
ALTER TABLE companies DROP COLUMN tickers;
