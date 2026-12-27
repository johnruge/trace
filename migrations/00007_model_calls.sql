-- +goose Up
-- One row per call to a model. It is added before the call with the most the call
-- could cost, and changed to the real cost afterwards. If Trace crashes in
-- between, the higher number stays, so spending is never undercounted.
CREATE TABLE model_calls (
    id                bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    run_id            bigint NOT NULL REFERENCES runs (id),
    job               text NOT NULL,
    model             text NOT NULL,
    cost_microdollars bigint NOT NULL CHECK (cost_microdollars >= 0),
    input_tokens      bigint,
    output_tokens     bigint,
    took_ms           bigint,
    made_at           timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX ON model_calls (run_id);
CREATE INDEX ON model_calls (made_at);
GRANT SELECT, INSERT, UPDATE (cost_microdollars, input_tokens, output_tokens, took_ms) ON model_calls TO trace_app;

-- +goose Down
DROP TABLE model_calls;
