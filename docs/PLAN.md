# Plan

`job-tracker` tracks a job search. It is multi-user from the start: each user owns their data (the tenant is the user, not an org), and accounts are made by command, with no signup.

## Goal and done

Keep, for every application, what the listing said, what was sent, what was answered and how it went. Reuse past answers and achievements, and let any MCP client look for patterns.

Done means: running locally behind auth, every screen works by hand, MCP works with read-only and write tokens, and the Fall 2026 sheet is imported.

## Scope

In:
- Applications with a listing snapshot (write-once), status history, notes, pay note, resume Doc link.
- Cover letters and answers as markdown (headings kept, copy button gives the raw text).
- Resume PDFs as versions that never change.
- Past jobs with pros and cons, and wins with skill tags.
- Search across applications, writing and wins.
- MCP at `/mcp` with bearer tokens. A read-only token sees no write tools.

Out for v1: Google OAuth or API calls in the app, auto-submitting, scraping listings, generating resume layouts, dashboards beyond search, email parsing, multiple users, deleting records.

## Behavior

- Statuses are fixed: saved, applied, screening, interviewing, offer, rejected, withdrawn.
- Every status change is recorded with a time and an optional note. Moving to `applied` sets the applied date if there is none.
- The same company, role and listing link can't be saved twice.
- A listing snapshot can be filled in once. After that a different value is refused.
- A new resume PDF is the next version. PDFs must start with `%PDF-` and be 5 MB or less (MCP: about 700 KB).
- An answer needs its question as the title. Writing is capped at 20,000 characters.
- Pasted HTML in writing is not rendered.
- Skill tags are lower-cased and de-duplicated, at most 20 per win.

## Data model

All tables get `id uuid`, `created_at`, `updated_at` unless noted. Every table below `users` and `sessions` also has `user_id`, and a child row's `(parent_id, user_id)` is a composite foreign key.

| Table | Key columns |
|---|---|
| `users`, `sessions` | as in pipeline and ledger |
| `api_tokens` | user_id, name, token_hash, can_write, last_used_at, expires_at, revoked_at. A token acts as its user |
| `searches` | name, ended_at (null = the active one; one per user). Applications belong to one |
| `applications` | search_id, company, role, listing_url, listing_text (write-once), status, applied_on, pay_note, notes, resume_doc_url, follow_up_on, contact, priority (hot/warm/cold, set by hand) |
| `application_events` | application_id, status, note, created_at |
| `documents` | application_id, kind (`cover_letter`, `answer`), title (the question), body (markdown) |
| `resume_pdfs` | application_id, version, filename, data (bytea). Never updated |
| `past_jobs` | employer, title, started_on, ended_on, pros, cons, notes |
| `wins` | past_job_id (optional), title, story, skills text[] |

## Stack

Same as pipeline.

- Go, Fiber v2, templ, htmx, plain CSS and JS
- Postgres, `database/sql` with pgx, plain SQL, goose migrations run on startup
- goldmark for markdown (raw HTML is dropped)
- Official Go MCP SDK, streamable HTTP at `/mcp`, bearer token
- Docker Compose for local Postgres (port 5434) and deploy
- Runs locally first (port 8092). Home server later, behind the tunnel, same as pipeline.

## Layout

```
cmd/api          server
cmd/createuser   make an account, or reset the password of the one with that email
internal/applications   applications and status history
internal/documents      cover letters, answers, resume PDFs
internal/wins           past jobs and wins
internal/mcp            tools over the domain packages
internal/server         routes, middleware, controllers
internal/views          templ pages
```

## Checkpoints

- [x] 0 Decisions
- [x] 1 Skeleton copied from pipeline, renamed
- [x] 2 Schema and domain packages, with tests
- [x] 3 MCP tools
- [x] 4 Web UI
- [ ] 5 Try it by hand, then import "Applications Fall 2026" through MCP
- [ ] 6 Move to the home server, after local use proves it
