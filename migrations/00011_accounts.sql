-- +goose Up
-- An account is only a private key. There is no name, email or password to leak.
CREATE TABLE accounts (
    id             bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    key_hash       bytea NOT NULL UNIQUE,
    save_questions boolean NOT NULL DEFAULT true,
    created_at     timestamptz NOT NULL DEFAULT now()
);

-- What someone asked, never what was found: running it again gives that.
CREATE TABLE questions (
    id         bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    account_id bigint NOT NULL REFERENCES accounts (id) ON DELETE CASCADE,
    question   text NOT NULL,
    asked_at   timestamptz NOT NULL DEFAULT now(),
    pinned     boolean NOT NULL DEFAULT false,
    UNIQUE (account_id, question)
);
CREATE INDEX questions_by_age ON questions (asked_at) WHERE NOT pinned;

-- Empty for a login made by the version before accounts, which no longer works.
ALTER TABLE sessions ADD COLUMN account_id bigint REFERENCES accounts (id) ON DELETE CASCADE;
CREATE INDEX sessions_by_account ON sessions (account_id);

GRANT SELECT, INSERT, UPDATE, DELETE ON accounts, questions TO trace_app;

-- +goose Down
ALTER TABLE sessions DROP COLUMN account_id;
DROP TABLE questions, accounts;
