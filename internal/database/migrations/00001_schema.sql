-- +goose Up
CREATE TABLE users (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    email text NOT NULL,
    password_hash text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX users_email_key ON users (lower(email));

CREATE TABLE sessions (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    token_hash text NOT NULL UNIQUE,
    previous_token_hash text,
    previous_valid_until timestamptz,
    rotated_at timestamptz NOT NULL,
    expires_at timestamptz NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX sessions_previous_token_hash_idx ON sessions (previous_token_hash);

-- Every table below users and sessions belongs to one user. A child row must
-- have the same user as its parent: the composite foreign keys enforce it.
CREATE TABLE applications (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id uuid NOT NULL REFERENCES users (id),
    company text NOT NULL CHECK (company <> ''),
    role text NOT NULL CHECK (role <> ''),
    listing_url text NOT NULL DEFAULT '',
    -- A snapshot of the listing, because listings get taken down. It can be
    -- filled in once and never changed (see the trigger below).
    listing_text text NOT NULL DEFAULT '',
    status text NOT NULL DEFAULT 'saved'
        CHECK (status IN ('saved', 'applied', 'screening', 'interviewing', 'offer', 'rejected', 'withdrawn')),
    applied_on date,
    pay_note text NOT NULL DEFAULT '',
    notes text NOT NULL DEFAULT '',
    -- The tailored copy of the resume in Google Docs.
    resume_doc_url text NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (id, user_id)
);
-- The same role at the same company is only a duplicate when the listing matches.
CREATE UNIQUE INDEX applications_duplicate_key ON applications (user_id, lower(company), lower(role), listing_url);
CREATE INDEX applications_status_idx ON applications (user_id, status);
CREATE INDEX applications_created_at_idx ON applications (user_id, created_at DESC);

-- +goose StatementBegin
CREATE FUNCTION applications_keep_listing() RETURNS trigger AS $$
BEGIN
    IF OLD.listing_text <> '' AND NEW.listing_text IS DISTINCT FROM OLD.listing_text THEN
        RAISE EXCEPTION 'the listing snapshot cannot be changed' USING ERRCODE = 'check_violation';
    END IF;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;
-- +goose StatementEnd

CREATE TRIGGER applications_keep_listing BEFORE UPDATE ON applications
    FOR EACH ROW EXECUTE FUNCTION applications_keep_listing();

-- Every status an application has had, newest last.
CREATE TABLE application_events (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id uuid NOT NULL REFERENCES users (id),
    application_id uuid NOT NULL,
    status text NOT NULL,
    note text NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL DEFAULT now(),
    FOREIGN KEY (application_id, user_id) REFERENCES applications (id, user_id)
);
CREATE INDEX application_events_application_id_idx ON application_events (user_id, application_id, created_at);

-- Cover letters and answers, as markdown. For an answer, title is the question.
CREATE TABLE documents (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id uuid NOT NULL REFERENCES users (id),
    application_id uuid NOT NULL,
    kind text NOT NULL CHECK (kind IN ('cover_letter', 'answer')),
    title text NOT NULL DEFAULT '',
    body text NOT NULL CHECK (body <> ''),
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    FOREIGN KEY (application_id, user_id) REFERENCES applications (id, user_id)
);
CREATE INDEX documents_application_id_idx ON documents (user_id, application_id);

-- The resume PDF as sent. A new upload is a new version; old ones never change.
CREATE TABLE resume_pdfs (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id uuid NOT NULL REFERENCES users (id),
    application_id uuid NOT NULL,
    version integer NOT NULL CHECK (version > 0),
    filename text NOT NULL CHECK (filename <> ''),
    data bytea NOT NULL CHECK (length(data) > 0),
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (user_id, application_id, version),
    FOREIGN KEY (application_id, user_id) REFERENCES applications (id, user_id)
);

-- +goose StatementBegin
CREATE FUNCTION resume_pdfs_frozen() RETURNS trigger AS $$
BEGIN
    RAISE EXCEPTION 'a saved resume PDF cannot be changed; add a new version' USING ERRCODE = 'check_violation';
END;
$$ LANGUAGE plpgsql;
-- +goose StatementEnd

CREATE TRIGGER resume_pdfs_frozen BEFORE UPDATE ON resume_pdfs
    FOR EACH ROW EXECUTE FUNCTION resume_pdfs_frozen();

CREATE TABLE past_jobs (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id uuid NOT NULL REFERENCES users (id),
    employer text NOT NULL CHECK (employer <> ''),
    title text NOT NULL DEFAULT '',
    started_on date,
    ended_on date,
    pros text NOT NULL DEFAULT '',
    cons text NOT NULL DEFAULT '',
    notes text NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (id, user_id)
);
CREATE INDEX past_jobs_user_id_idx ON past_jobs (user_id);

CREATE TABLE wins (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id uuid NOT NULL REFERENCES users (id),
    past_job_id uuid,
    title text NOT NULL CHECK (title <> ''),
    story text NOT NULL DEFAULT '',
    skills text[] NOT NULL DEFAULT '{}',
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    -- With no past job (NULL) this is not checked; with one, it must be the same user's.
    FOREIGN KEY (past_job_id, user_id) REFERENCES past_jobs (id, user_id)
);
CREATE INDEX wins_past_job_id_idx ON wins (user_id, past_job_id);
-- Skill search always adds a user_id filter. A GIN index can't lead with it.
CREATE INDEX wins_skills_idx ON wins USING gin (skills);

-- +goose Down
DROP TABLE wins, past_jobs, resume_pdfs, documents, application_events, applications, sessions, users;
DROP FUNCTION applications_keep_listing();
DROP FUNCTION resume_pdfs_frozen();
