-- +goose Up
-- A short-lived, single-use link for uploading one resume PDF to one
-- application without sending the file through an AI client. Only a SHA-256 of
-- the secret is kept. The secret names its owner, so looking one up has no user.
CREATE TABLE upload_links (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id uuid NOT NULL REFERENCES users (id),
    application_id uuid NOT NULL,
    token_hash text NOT NULL UNIQUE,
    expires_at timestamptz NOT NULL,
    used_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT now(),
    FOREIGN KEY (application_id, user_id) REFERENCES applications (id, user_id)
);
CREATE INDEX upload_links_user_id_idx ON upload_links (user_id, application_id, created_at DESC);

-- +goose Down
DROP TABLE upload_links;
