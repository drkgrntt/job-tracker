# job-tracker

A small job-search tracker. Each person has their own login and their own data. See `docs/`.

## Run it locally

Needs Go 1.26, Docker and `templ` (`go install github.com/a-h/templ/cmd/templ@v0.3.977`).

```
cp .env.example .env          # then set DB_PASSWORD and TIMEZONE
make docker-run               # local Postgres on port 5434
go run ./cmd/createuser -email you@example.com   # once per person; refuses an email that already exists
# go run ./cmd/createuser -email you@example.com -reset   # new password for an existing account (signs them out, revokes their tokens)
# Signed-in users change their own password on the Account page under Settings (signs out every other session, keeps API tokens).
make run                      # http://localhost:8092
```

## Use it from an MCP client

To connect Claude or ChatGPT, add a custom connector with the address `https://<your host>/mcp`. It sends you to the app to log in and approve it; tick "Allow changes" there to let it write. Connected apps are listed, and disconnected, under Settings. This needs HTTPS and `APP_BASE_URL` set to the public address.

Make a token on Settings > API tokens (tick "Allow changes" to write), then for Claude Code:

```
claude mcp add --transport http jobs http://localhost:8092/mcp --header "Authorization: Bearer YOUR_TOKEN"
```

Any client that speaks remote MCP with a bearer header works. Cloud-hosted clients can't reach `localhost`.

`make all` builds and tests. Tests start their own Postgres containers. CI also runs `govulncheck ./...`.
