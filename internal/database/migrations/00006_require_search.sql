-- +goose Up
-- Now that every row has a search, require one. The same role at the same
-- company is a duplicate only within one search, so a later search can apply
-- again.
ALTER TABLE applications ALTER COLUMN search_id SET NOT NULL;
DROP INDEX applications_duplicate_key;
CREATE UNIQUE INDEX applications_duplicate_key ON applications (user_id, search_id, lower(company), lower(role), listing_url);

-- +goose Down
DROP INDEX applications_duplicate_key;
CREATE UNIQUE INDEX applications_duplicate_key ON applications (user_id, lower(company), lower(role), listing_url);
ALTER TABLE applications ALTER COLUMN search_id DROP NOT NULL;
