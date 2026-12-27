-- +goose Up
-- about: what the page was showing when the question was asked, such as $AAPL.
ALTER TABLE runs ADD COLUMN about text;
-- After a restore, recent spending is carried over in a row without a run.
ALTER TABLE model_calls ALTER COLUMN run_id DROP NOT NULL;

-- +goose Down
DELETE FROM model_calls WHERE run_id IS NULL;
ALTER TABLE model_calls ALTER COLUMN run_id SET NOT NULL;
ALTER TABLE runs DROP COLUMN about;
