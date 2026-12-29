# Status

Start here. Update at every checkpoint and before stopping.

## Now

Built and tested, not yet used by hand. Multi-user (the tenant is the user) added 2026-12-23. Nothing committed and not deployed. Runs locally only.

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
- Open from the 2026-12-23 security audit: tokens never expire (low); the SQL lint only checks that a query mentions `user_id`, not that it filters by it, and the MCP "refused" check accepts any error (test gaps). The login lockout and `createuser` takeover findings are fixed.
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
- The service worker failed to register in that browser (console error fetching `/static/sw.js`). Not investigated. Pipeline's PWA files were copied as they were.
- `cmd/createuser`, backups, the Docker image and `deploy/` were renamed only. Not run.
- No real MCP client has connected yet. The tests use the Go SDK client.

## Known limits

- Lists stop at 500 (50 per list over MCP) and say there is more.
- Search is plain `ILIKE`, fine for hundreds of applications.

## 2026-12-29: Account page (branch `account-page`)

- `/account`: signed-in users change their own password (current password, new, confirm). Ends their other sessions, keeps API tokens, caps wrong guesses at 10 an hour per user. Tests in `internal/auth` and `internal/server/account_test.go`; each was shown to fail when its code was broken.
- One-line "what this page is for" notes added under the Applications, Writing, Wins and Past jobs headings (Searches and Tokens already had one).
- Viewed 2026-12-29 on a scratch database at desktop and 375px wide: the Account page (empty, wrong password, success) and the new briefs. Uncommitted, not deployed.
