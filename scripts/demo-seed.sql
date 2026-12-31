-- Gives the demo account a fresh set of made-up data, dated around today.
-- Safe to run as often as you like: it only deletes rows belonging to the demo
-- account, and it runs in one transaction. scripts/demo-reset.sh runs it.

BEGIN;

INSERT INTO users (id, email, password_hash)
    VALUES ('de300000-0000-4000-8000-000000000002', 'demo@example.com', '!')
    ON CONFLICT (id) DO NOTHING;

CREATE TEMP TABLE demo ON COMMIT DROP AS
    SELECT 'de300000-0000-4000-8000-000000000002'::uuid AS usr;

DELETE FROM upload_links       WHERE user_id = (SELECT usr FROM demo);
DELETE FROM api_tokens         WHERE user_id = (SELECT usr FROM demo);
DELETE FROM wins               WHERE user_id = (SELECT usr FROM demo);
DELETE FROM past_jobs          WHERE user_id = (SELECT usr FROM demo);
DELETE FROM resume_pdfs        WHERE user_id = (SELECT usr FROM demo);
DELETE FROM documents          WHERE user_id = (SELECT usr FROM demo);
DELETE FROM application_events WHERE user_id = (SELECT usr FROM demo);
DELETE FROM applications       WHERE user_id = (SELECT usr FROM demo);
DELETE FROM searches           WHERE user_id = (SELECT usr FROM demo);

INSERT INTO searches (user_id, name, created_at, ended_at)
SELECT usr, 'Last spring', now() - interval '300 days', now() - interval '220 days' FROM demo;
INSERT INTO searches (user_id, name, created_at)
SELECT usr, 'This search', now() - interval '75 days' FROM demo;

INSERT INTO applications (user_id, search_id, company, role, listing_url, listing_text, status, applied_on, pay_note, notes, follow_up_on, contact, priority, updated_at)
SELECT s.user_id, s.id, v.company, v.role, 'https://example.com/jobs/' || v.n, v.listing, v.status,
       CURRENT_DATE - v.applied, v.pay, v.notes, CURRENT_DATE + v.follow, v.contact, v.prio,
       now() - v.n * interval '1 hour'
FROM (VALUES
    (1,  'Northwind Labs',        'Senior Full-Stack Engineer', 'interviewing', 21,        '$165k to $185k',    'Second round is a system design conversation with the platform team.', -3,        'Priya Shah',  'hot',  'We build scheduling tools for clinics. You will own services in Go and interfaces in React.'),
    (2,  'Harbor & Pine',         'Staff Web Developer',        'screening',     9,        '$170k',             'Recruiter screen went well.',                                           2,        'Marcus Webb', 'hot',  ''),
    (3,  'Copperline Health',     'Backend Engineer, Go',       'applied',      14,        '$150k to $170k',    '',                                                                     -1,        'Dana Ortiz',  'warm', ''),
    (4,  'Fieldstone Software',   'Senior TypeScript Engineer', 'applied',       6,        '',                  '',                                                                      5,        '',            'warm', ''),
    (5,  'Bluegrass Data',        'Product Engineer',           'offer',        40,        '$172k plus equity', 'Offer in hand. Answer due soon.',                                       3,        'Sam Rivera',  'hot',  ''),
    (6,  'Tidewater Systems',     'Platform Engineer',          'applied',      18,        '$155k',             '',                                                                      NULL,     '',            'cold', ''),
    (7,  'Meadowlark',            'Frontend Lead',              'saved',        NULL,      '$160k',             'Looks like a good fit. Tailor the resume first.',                       NULL,     '',            'warm', ''),
    (8,  'Juniper Freight',       'Software Engineer III',      'saved',        NULL,      '',                  '',                                                                      NULL,     '',            '',     ''),
    (9,  'Oakridge Credit Union', 'Web Application Developer',  'rejected',     50,        '$130k',             'Went with an internal candidate.',                                      NULL,     '',            'cold', ''),
    (10, 'Lumen Studio',          'Full-Stack Developer',       'rejected',     33,        '',                  '',                                                                      NULL,     '',            '',     ''),
    (11, 'Cardinal Robotics',     'Senior Software Engineer',   'interviewing', 27,        '$180k',             'Onsite next.',                                                          6,        'Lee Tran',    'warm', '')
) v(n, company, role, status, applied, pay, notes, follow, contact, prio, listing)
JOIN searches s ON s.user_id = (SELECT usr FROM demo) AND s.ended_at IS NULL;

INSERT INTO application_events (user_id, application_id, status, note, created_at)
SELECT user_id, id, 'applied', '', applied_on + time '14:00' FROM applications
WHERE user_id = (SELECT usr FROM demo) AND applied_on IS NOT NULL;
INSERT INTO application_events (user_id, application_id, status, note, created_at)
SELECT user_id, id, status,
       CASE status WHEN 'interviewing' THEN 'Moved forward after the phone screen' ELSE '' END,
       now() - interval '4 days'
FROM applications WHERE user_id = (SELECT usr FROM demo) AND status NOT IN ('applied', 'saved');

INSERT INTO documents (user_id, application_id, kind, title, body)
SELECT a.user_id, a.id, v.kind, v.title, v.body FROM (VALUES
    ('Northwind Labs', 'cover_letter', '', E'Dear hiring team,\n\nI have spent eight years building web applications people rely on every day. Your clinic scheduling work is the kind of problem I like: **real users, real constraints**.\n\nThank you for reading.'),
    ('Northwind Labs', 'answer', 'Tell us about a project you are proud of.', 'I rebuilt a billing flow that failed a few times a week. After the change, support tickets about it stopped.'),
    ('Harbor & Pine',  'answer', 'Why this company?', 'I like small teams that ship carefully and talk to their users.')
) v(company, kind, title, body)
JOIN applications a ON a.company = v.company AND a.user_id = (SELECT usr FROM demo);

INSERT INTO past_jobs (user_id, employer, title, started_on, ended_on, pros, cons, notes)
SELECT demo.usr, v.employer, v.title, v.started, v.ended, v.pros, v.cons, v.notes FROM demo, (VALUES
    ('Riverbend Analytics', 'Senior Developer', CURRENT_DATE - 1400, NULL::date, 'Good mentors and calm releases.', 'Slow to decide on tooling.', 'Ask Jordan for a reference.'),
    ('Stonegate Media', 'Web Developer', CURRENT_DATE - 2800, CURRENT_DATE - 1430, 'Lots of ownership.', 'On call too often.', '')
) v(employer, title, started, ended, pros, cons, notes);

INSERT INTO wins (user_id, past_job_id, title, story, skills)
SELECT p.user_id, p.id, v.title, v.story, v.skills FROM (VALUES
    ('Riverbend Analytics', 'Cut report load time from 12s to 1s', 'Added the missing indexes and moved the heavy rollups to a nightly job.', ARRAY['postgres','performance']),
    ('Riverbend Analytics', 'Mentored two new developers', 'Weekly pairing until both were shipping on their own.', ARRAY['mentoring']),
    ('Stonegate Media', 'Moved deploys from hand steps to one command', 'Releases went from a half day to ten minutes.', ARRAY['devops','go'])
) v(employer, title, story, skills)
JOIN past_jobs p ON p.employer = v.employer AND p.user_id = (SELECT usr FROM demo);

COMMIT;
