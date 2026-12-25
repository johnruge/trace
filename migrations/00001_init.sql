-- +goose Up
-- Tables are owned by trace_owner, which runs migrations. The running app
-- connects as trace_app and receives only the rights granted below.

CREATE TABLE sessions (
    -- Keyed SHA-256 of the cookie, so a leaked table cannot be used to log in.
    token_hash bytea PRIMARY KEY,
    created_at timestamptz NOT NULL DEFAULT now(),
    expires_at timestamptz NOT NULL
);

CREATE TABLE companies (
    cik    bigint PRIMARY KEY,
    name   text NOT NULL
);

CREATE TABLE filings (
    accession    text PRIMARY KEY,
    cik          bigint NOT NULL REFERENCES companies (cik),
    form         text NOT NULL,
    filing_date  date NOT NULL,
    -- Exactly as the SEC sent it. Interpreting its time zone is phase 3 work.
    accepted_raw text NOT NULL,
    items        text[] NOT NULL DEFAULT '{}',
    saved_at     timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX filings_by_company ON filings (cik, filing_date DESC);

CREATE TABLE documents (
    id         bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    accession  text NOT NULL REFERENCES filings (accession),
    name       text NOT NULL,
    doc_type   text NOT NULL,
    url        text NOT NULL,
    -- content is the untouched download; body_text is what quotes are checked against.
    content    bytea NOT NULL,
    sha256     bytea NOT NULL,
    body_text  text NOT NULL,
    fetched_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (accession, name)
);

GRANT SELECT, INSERT, DELETE ON sessions TO trace_app;
GRANT SELECT, INSERT, UPDATE ON companies TO trace_app;
-- Evidence can be added but never changed or deleted by the app.
GRANT SELECT, INSERT ON filings, documents TO trace_app;

-- +goose Down
DROP TABLE documents, filings, companies, sessions;
