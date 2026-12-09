-- Accounts and their sessions. Sessions store SHA-256 of the token, never the token.
CREATE SCHEMA IF NOT EXISTS account;

CREATE TABLE account.accounts (
  id            bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  username      text        NOT NULL,
  password_hash bytea       NOT NULL,
  settings      jsonb,
  created_at    timestamptz NOT NULL
);
CREATE UNIQUE INDEX accounts_username_key ON account.accounts (lower(username));

CREATE TABLE account.sessions (
  token_hash text        PRIMARY KEY,
  account_id bigint      NOT NULL REFERENCES account.accounts (id) ON DELETE CASCADE,
  created_at timestamptz NOT NULL
);
CREATE INDEX sessions_account_id_idx ON account.sessions (account_id);
