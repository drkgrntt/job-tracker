-- +goose Up
-- New tokens get an expiry from the app. Tokens made before this keep NULL,
-- which means "never expires", so nothing that works today stops working. Set
-- them by hand (UPDATE api_tokens SET expires_at = ...) if they should lapse.
ALTER TABLE api_tokens ADD COLUMN expires_at timestamptz;

-- +goose Down
ALTER TABLE api_tokens DROP COLUMN expires_at;
