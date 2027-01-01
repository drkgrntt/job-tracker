# Deploy

Every step here touches production and needs the user's go-ahead.

## Before

- Either a DNS record for `jobs.example.com` pointing at the server (nginx), or a Cloudflare Tunnel public hostname for it pointing at `http://localhost:8092` (tunnel; Cloudflare makes the DNS record).
- A private Cloudflare R2 bucket and an API token limited to it (Object Read & Write).
- Port 8092 free on the server (`ss -ltn`). If not, change `PORT` (and `deploy/nginx.conf` or the tunnel hostname's target).

## 1. Code and env

Clone the repo onto the server (or copy it with a `git bundle`), then `cp .env.example .env`,
`chmod 600 .env` and set:

| Name | Value |
|---|---|
| `APP_ENV` | `production` (backups run only with exactly this) |
| `PORT` | `8092` |
| `APP_BASE_URL` | `https://<your domain>`. The setup script takes the site name from this |
| `TIMEZONE` | such as `America/Chicago` |
| `DB_HOST` `DB_PORT` | `localhost` `5432` |
| `DB_DATABASE` `DB_USERNAME` | `jobtracker` |
| `DB_PASSWORD` | letters and digits |
| `R2_ACCOUNT_ID` `R2_ACCESS_KEY_ID` `R2_SECRET_ACCESS_KEY` `R2_BUCKET` | from Cloudflare; the bucket is `jobtracker` |

For "Forgot password?" and changing an account's email, also set `MG_DOMAIN`, `MG_KEY` and
`MG_FROM` (and `MG_API_BASE` for an EU domain). Without all three, both are off. Mail is sent
as "job tracker", whatever name `MG_FROM` has.

## 2. Set up

`sudo deploy/server-setup.sh you@example.com` makes the database, starts the app, makes the
account and configures nginx and TLS.

Behind a Cloudflare Tunnel, run `sudo deploy/server-setup.sh you@example.com --tunnel` instead. It does
everything except nginx and TLS; the tunnel hostname handles those. The app already reads
`CF-Connecting-IP` for its rate limits.

Then in Cloudflare: with nginx, turn the proxy on and set SSL/TLS to **Full (strict)** (not needed
for a tunnel); either way turn **Email
Address Obfuscation** off (it injects a script the app's security policy blocks).

## 3. Check

- `https://jobs.example.com/health` answers, and signing in works.
- `docker compose logs web` shows no errors.
- Make a token on the Tokens page and connect Claude Code:
  `claude mcp add --transport http jobs https://jobs.example.com/mcp --header "Authorization: Bearer YOUR_TOKEN"`

## 4. Backups and restore test

Backups run nightly at 03:40. Failures are only logged. The next morning:

1. `docker compose logs web | grep -i backup` shows `database backed up`.
2. Download the newest `backups/jobs-*.dump` from R2.
3. `scripts/restore-test.sh FILE`, compare the row counts, then delete the file.

Kept: every backup for 30 days, one a week to 6 months, one a month to 7 years.

## Update

Pull the new bundle, then `docker compose up -d --build`. Migrations run on start.

## Request access (optional)

Set `ACCESS_FORM_URL` to the forms service and `TURNSTILE_SITE_KEY` to its public Turnstile site key. If the service checks for a human and the key is unset, every request is refused.
