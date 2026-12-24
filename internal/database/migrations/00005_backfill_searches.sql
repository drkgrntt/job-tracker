-- +goose Up
-- Every user who already has applications gets one active search holding them.
INSERT INTO searches (user_id, name)
SELECT DISTINCT user_id, 'First search' FROM applications
ON CONFLICT DO NOTHING;
UPDATE applications a SET search_id = s.id
FROM searches s
WHERE s.user_id = a.user_id AND s.ended_at IS NULL AND a.search_id IS NULL;

-- +goose Down
-- Nothing to undo on its own: 00004's down drops the column and the table.
SELECT 1;
