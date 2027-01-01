# Status

Start here. Update at every checkpoint and before stopping.

## Now

Built and tested, not yet used by hand. Multi-user (the tenant is the user) added 2026-12-23. Nothing committed and not deployed. Runs locally only.

2026-12-29: branch `update-application` adds the MCP tool `update_application` (notes added or replaced, pay note, priority, follow-up date; each edit logged in the status history; status and the listing snapshot untouched). Built and tested, not pushed or deployed.

2026-12-30: branch `resume-upload-url` adds MCP tool `get_resume_upload_url` and the public `PUT /upload/<secret>` route (migration 00008, package `uploadlinks`). Built and tested, not pushed or deployed. Deploy runs the migration.

2026-12-30: branch `request-access` adds a public `GET /request-access` page (off unless `ACCESS_FORM_URL` is an https URL). It posts to the external forms service and stores nothing. Built test-first, not committed, not deployed.

2026-12-30: branch `ux-pass` fixes web form annoyances: "Applied on" fills with today when a new application is set to Applied, create forms autofocus, a refused cover letter or answer keeps its text, search delete asks first, past job pages link to "new win", and skill links with punctuation work. Web pages also use the browser's timezone (cookie `tz` set by `app.js`, falling back to `TIMEZONE`; MCP and jobs keep `TIMEZONE`). Built and tested, not committed or deployed; not viewed in a browser.

2026-12-30: branch `design` restyles the web UI to match pipeline's new look (indigo accent, one-row header, grouped panels, a status path on the home page). `make all` passes. Not committed or deployed; not viewed in a browser.

## OAuth sign-in for MCP connectors (not committed, not deployed, migration 00010)

Claude and ChatGPT can connect by signing in, through appkit's `oauth` package. Needs appkit v0.9.0 in `go.mod`, which is not tagged yet, so it does not build without a `go.work` until then. Not tried with a real Claude or ChatGPT client.

## Needs the user

- [ ] Run it locally and try it (see the README).
- [ ] Confirm the choices below.
- [ ] Say when to import "Applications Fall 2026" through MCP.

### Choices to confirm

- Statuses are fixed at seven, and can move in any direction.
- No delete anywhere in v1, web or MCP.
- Listing snapshots are write-once. A typo can't be fixed.
- Repo is private. Not yet on GitHub.
- No signup page and no row-level security (see `DECISIONS.md`). Fine for people the owner adds; revisit before hosting strangers.
- From the 2026-12-23 security audit, all fixed: new tokens expire after 365 days (tokens made earlier have no expiry until set by hand), the SQL lint now requires `user_id` in the WHERE clause or the INSERT columns, and the MCP cross-tenant check asserts "not found". The login lockout and `createuser` takeover findings are fixed too.
- TODO: nightly backups to R2 are copied from pipeline but untested here, and local use needs none.

## Checkpoints

- [x] 0 Decisions
- [x] 1 Skeleton copied and renamed
- [x] 2 Schema and domain packages, with tests
- [x] 3 MCP tools
- [x] 4 Web UI
- [x] 4b Per-user data: `user_id` everywhere, tenancy tests, `createuser` per person
- [ ] 5 Try it by hand, then import the Fall 2026 sheet
- [ ] 6 Home server

## Not verified

- Viewed in Chromium on 2026-12-23 at desktop and 375px wide: the applications list, one application, wins, and the new-application form. Not viewed: edit forms, past jobs, writing search, the PDF upload form, the tokens page. No real phone. The follow-up, contact and priority fields (form, list, "Follow up" box) are covered by tests but not yet viewed in a browser. Searches (the Searches page, the closed-search view and the Follow up box) were viewed at desktop and 375px wide on a scratch database on 2026-12-23.
- The copy button's clipboard write was not tried (tests only check that it holds the raw markdown).
- The service worker failed to register in the Claude browser pane ("unknown error when fetching the script"). Not an app bug: the same error appears for a bare `sw.js` served by Python's http.server, and the app serves `/static/sw.js` correctly (200, JS type, `Service-Worker-Allowed: /`). Registration is untested in a normal Chrome or on a phone.
- `cmd/createuser`, backups, the Docker image and `deploy/` were renamed only. Not run.
- No real MCP client has connected yet. The tests use the Go SDK client.

## Known limits

- Lists stop at 500 (50 per list over MCP) and say there is more.
- Search is plain `ILIKE`, fine for hundreds of applications.

## 2026-12-29: Account page (branch `account-page`)

- `/account`: signed-in users change their own password (current password, new, confirm). Ends all their sessions and gives this browser a new one, keeps API tokens, caps wrong guesses at 10 an hour per user. Tests in `internal/auth` and `internal/server/account_test.go`; each was shown to fail when its code was broken.
- One-line "what this page is for" notes added under the Applications, Writing, Wins and Past jobs headings (Searches and Tokens already had one).
- Viewed 2026-12-29 on a scratch database at desktop and 375px wide: the Account page (empty, wrong password, success) and the new briefs. Uncommitted, not deployed.
