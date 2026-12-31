# Decisions and why

Add new ones at the bottom. Don't rewrite old ones, supersede them.

| Decision | Why | Cost accepted |
|---|---|---|
| Same stack, auth and MCP pattern as pipeline and ledger | Known to work, one way to run all three | A templ generate step |
| Local first, home server later | Nothing to host or expose until the app proves useful | Cloud AI clients can't reach `localhost` |
| Claude does the Google Docs steps, the app never calls Google | No Google OAuth to build or secure | The "copy the resume Doc" step needs a client with a Drive connector. Without one it is manual |
| Every MCP write has a UI equivalent | The app can't depend on one AI | More screens to build |
| Resume stays a formatted Google Doc, copied per application | Custom formatting is the part of the process worth keeping | The app stores a link and the PDF as sent, not the layout |
| Cover letters and answers are markdown in the app | They are generic text. Headings are kept | Not formatted like a Doc |
| Listing snapshot is write-once, enforced by a database trigger | Listings get taken down, and the record must stay what it was when applied | A typo in a saved snapshot can't be fixed |
| Resume PDFs are versions, enforced by a trigger | "What was actually sent" must stay true | The database grows by the PDF size each time |
| PDFs live in Postgres (bytea) | One thing to back up and restore | Fine at this size. Move to files or R2 if it grows |
| Body limit raised to 6 MB for the whole app | Resume PDF upload by form | A signed-out request can send up to 6 MB before it is refused |
| MCP uploads limited by the 1 MB request cap | PDFs go through the UI when large | Base64 PDFs over about 700 KB don't fit |
| MCP cannot delete, and nothing deletes in v1 | A mistake there is hard to undo | Wrong records stay. Edit them instead |
| goldmark added for markdown | Headings must render. Raw HTML is dropped, so pasted text can't add markup | One more dependency |
| Private repo | It will hold real application detail in tests and docs over time | None |
| Multi-user, the tenant is the user (2026-12-23) | Same reason as pipeline and ledger: other people may use it. An org adds nothing here, since a job search is personal. Sharing, if ever wanted, is a read-only link or token | A different pattern from pipeline and ledger, which use orgs for shared business books |
| Accounts by `createuser`, no signup (2026-12-23) | Safest start. Signup needs email verification, reset, rate limits and abuse handling | Each person is added by me on the server |
| `user_id` on every owned table, composite foreign keys, a lint test and cross-tenant tests | A missed filter leaks someone's job search. Tests catch it, docs don't | Every new table, route and tool needs a two-user check |
| No row-level security yet | Explicit predicates are tested first. RLS also needs a non-owner database role and per-request settings | A bug in a query is not stopped by the database. Revisit before hosting strangers |
| Login guesses are capped at 10 an hour per address and account, 100 an hour per account from anywhere, 10 requests per address per 5 minutes, with only a logged warning past 500 an hour across all accounts (2026-12-31) | A per-account cap of 10 let anyone who knew an email lock its owner out | Guessing spread over many addresses gets 100 tries an hour, and enough of them can still lock an account for an hour |
| `createuser` refuses an existing email; `-reset` is a separate flag and refuses an unknown email (2026-12-23) | A "create" for an email that exists must not quietly take over that account, and a typo must not make a new one | Two commands to remember |
| nginx body limit 6 MB, same as the app | 1 MB would block resume PDFs between 1 and 5 MB with a 413 before the app sees them | A signed-out request can send up to 6 MB (already accepted above) |
| Light CRM on applications: follow-up date, one contact name, hot/warm/cold set by hand (2026-12-23) | Covers "who do I nudge and when" and "what first" without a second tool. No pay score: pay is in the notes and the call is mine | A contact is one free-text name, not a record. Referral history or several contacts per job would mean a contacts table, and pipeline already does that |
| Job searches: applications belong to a search; one is active, closed ones stay readable (2026-12-23) | A new round of applying in years should start clean without losing what was said before. Wins, past jobs and the writing search stay across searches | Starting a search closes the old one; "Make active" reopens any closed one (so a mistake can be undone), and only an empty search can be deleted, so no application is ever lost this way. The first search is made on first use. Reapplying to the same role is allowed in a later search. Down-migrating 00006 fails if the same role was applied for in two searches |
| Users change their own password on an Account page (2026-12-29) | Accounts are made by command with a temporary password, so a person added by the owner must be able to replace it without the server. Needs the current password, caps wrong guesses at 10 an hour per user, ends all their sessions and signs this browser in again | A change keeps API tokens working (unlike `createuser -reset`, which is recovery and revokes them). No email reset: a forgotten password still means the owner runs `-reset` |
| Resume upload links: `get_resume_upload_url` makes a 15-minute, single-use link; `PUT /upload/<secret>?filename=` saves the PDF as the next version, with no cookie or Origin (2026-12-30) | Base64 through the model is capped near 700 KB and wastes tokens; curl from the user's machine sends the file directly. The secret in the path is the credential, like an API token: 256 random bits, only its hash stored, bound to one application and one use. A refused file (not a PDF, too big) does not use the link up | A leaked link works until it is used or lapses. 10 bad guesses per address per 5 minutes block that client. The link shows in the URL, so it may land in shell history or proxy logs; the lifetime is the limit |
