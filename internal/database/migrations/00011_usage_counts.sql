-- +goose Up
-- How often each signed-in page and MCP tool is used: counters only, by route
-- pattern or tool name. See github.com/drkgrntt/appkit/usage.
CREATE TABLE usage_counts (
    user_id uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    day date NOT NULL,
    kind text NOT NULL CHECK (kind IN ('page', 'tool')),
    name text NOT NULL CHECK (length(name) <= 200),
    count bigint NOT NULL,
    PRIMARY KEY (user_id, day, kind, name)
);

-- +goose Down
DROP TABLE usage_counts;
