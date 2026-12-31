package auth

import "github.com/google/uuid"

// DemoUserID is the account scripts/demo-seed.sql makes. Its login is handed to
// outsiders, so it can't change its own password.
var DemoUserID = uuid.MustParse("de300000-0000-4000-8000-000000000002")
