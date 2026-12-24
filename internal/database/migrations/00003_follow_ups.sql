-- +goose Up
-- A date to follow up on, who the contact is, and a hand-set priority. All
-- optional, so existing rows and older code keep working.
ALTER TABLE applications
    ADD COLUMN follow_up_on date,
    ADD COLUMN contact text NOT NULL DEFAULT '',
    ADD COLUMN priority text NOT NULL DEFAULT '' CHECK (priority IN ('', 'hot', 'warm', 'cold'));
-- The "due soon" list asks for one user's applications by follow-up date.
CREATE INDEX applications_follow_up_idx ON applications (user_id, follow_up_on) WHERE follow_up_on IS NOT NULL;

-- +goose Down
DROP INDEX applications_follow_up_idx;
ALTER TABLE applications DROP COLUMN priority, DROP COLUMN contact, DROP COLUMN follow_up_on;
