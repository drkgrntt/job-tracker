-- +goose Up
-- A job search is a round of applying. Each user has one active search at a
-- time; closed ones stay readable. This step only adds things: applications
-- get a nullable search_id, so older code keeps working until it is filled in
-- (00005) and required (00006).
CREATE TABLE searches (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id uuid NOT NULL REFERENCES users (id),
    name text NOT NULL CHECK (name <> ''),
    ended_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (id, user_id)
);
-- At most one active search per user.
CREATE UNIQUE INDEX searches_one_active_idx ON searches (user_id) WHERE ended_at IS NULL;
CREATE INDEX searches_user_created_idx ON searches (user_id, created_at DESC);

ALTER TABLE applications ADD COLUMN search_id uuid;
ALTER TABLE applications ADD FOREIGN KEY (search_id, user_id) REFERENCES searches (id, user_id);

-- +goose Down
ALTER TABLE applications DROP COLUMN search_id;
DROP TABLE searches;
