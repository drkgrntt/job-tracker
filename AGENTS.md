# AGENTS.md

A small job-search tracker. Each user has their own private data (the tenant is the user, not an org): applications with a frozen listing snapshot, status history, cover letters and answers, the resume PDF as sent, and a log of wins and lessons from past jobs.

- Where we are: `docs/STATUS.md` (read first, update before stopping)
- What to build: `docs/PLAN.md`
- Why: `docs/DECISIONS.md`
- Private: `docs/PRIVATE.md` (ignored by git; read if present). Server details go there.
- This repo is private, but it holds real job-search data in the database, never in files. Test data is made up.

## Rules that always apply

- Many users, each with their own data. Accounts are made by command (`cmd/createuser`, once per person); there is no signup. Every route requires auth (`/mcp` takes an API token or an OAuth access token instead; `/oauth/register`, `/oauth/authorize`, `/oauth/token` and `/.well-known/` (sign-in for MCP connectors) are public; `/request-access` is a 404 unless `ACCESS_FORM_URL` is set; the account recovery paths `/forgot-password`, `/reset-password`, `/confirm-email`, `/account-link.js` are public too). A new route is protected by default; `public()` in `middleware/auth.go` lists the exceptions.
- MCP clients can also sign in with OAuth: appkit's `oauth` package, mounted from `controllers/oauth.controller.go` (`/oauth/*`, metadata under `/.well-known/`; only `/oauth/register` and `/oauth/token` skip the origin check). A connection is for one account. Disconnect, a new password, sign out everywhere end it; API tokens are separate and unchanged. The redirect address list is in appkit (`oauth/redirect.go`).
- Usage counts: appkit's `usage` package counts signed-in pages (by route pattern) and MCP tool calls per user and UTC day in `usage_counts`, kept a year, demo left out (`middleware/usage.go`). Each user reads their own with the `usage_report` tool. Only a route pattern or a registered tool name is ever stored: never pass it request text.
- Tenancy rules (enforced by `internal/tenancy` and `internal/server/tenancy_test.go`; if a rule and a test disagree, fix the test only with the owner's say-so):
  1. Every owned table has `user_id uuid NOT NULL REFERENCES users`. A new table is either owned (add it to `owned` in the tenancy test) or global (`users`, `sessions`). There is no third kind.
  2. Every SQL statement on an owned table filters or inserts `user_id`. The lint test reads the Go source. The only exemption is marked `tenant:exempt` (token lookup by secret) plus the whole-database backup.
  3. The user comes from the session or API token, put in the context by middleware (`userctx`). Never from a form field, query string, URL, JSON body or header.
  4. Look up by id AND user: `WHERE id = $1 AND user_id = $2`. A miss is 404, never 403, so another user's ids look like they don't exist.
  5. A child row takes its user from its parent, and the composite foreign key `(parent_id, user_id)` refuses a mismatch.
  6. `userctx.From` fails when there is no user. Never default to a "first user". Fail closed.
  7. A new route or MCP tool ships with a cross-tenant check in the same change: user A's record, user B's request, expect 404 or nothing, and A's row unchanged. The route and tool tests fail until you add it. Use two users in fixtures.
  8. Unique indexes on owned tables start with `user_id`.
  9. `createuser` only creates; an existing email is refused. `createuser -reset` sets a new password for an existing account and ends only that user's sessions and tokens. The Account page (`POST /account`) lets a signed-in user change their own password: it needs the current one, takes the user from the session, caps wrong guesses per user, ends their other sessions and keeps their API tokens. Forgot password, change email and sign out everywhere are appkit's `account` package, mounted in `controllers/account.controller.go`; they need the Mailgun variables (except sign out everywhere), refuse the demo account, and a trigger on `users` drops pending links when the password or email changes. A web password reset does what `createuser -reset` does (`auth.Recover`): ends sessions and revokes API tokens. Confirming a new email needs that account's session.
  10. Errors, logs and exports never include another user's data or ids.
  11. When unsure whether something is per-user, treat it as per-user and ask.
- SQL and business rules live in `internal/<domain>`, not in handlers or MCP tools.
- Every MCP write has a web UI equivalent. The app must work with no AI connected.
- The listing snapshot is write-once and resume PDFs are never changed (the database enforces both). New versions are new rows.
- Google Docs stays outside the app: Claude copies the resume Doc with its own connector and records the link and PDF here. No Google OAuth in this repo.
- Never commit `.env` or real resumes, listings or answers. `*.pdf` and dumps are git-ignored.
- Don't add features or dependencies outside the plan without asking.
- Separate database from pipeline and ledger.
