// Package uploadlinks makes the one-time links that let a resume PDF go from the
// user's machine straight to the tracker, so the file never passes through an
// AI client. A link belongs to one application, works once and lapses after
// Lifetime. Only a SHA-256 of its secret is stored.
package uploadlinks

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"job-tracker/internal/apperr"
	"job-tracker/internal/documents"
	"job-tracker/internal/userctx"
)

const (
	prefix = "up_"
	// Lifetime is how long a new link works.
	Lifetime = 15 * time.Minute
)

// ErrNoLink means the secret is unknown, used or expired.
var ErrNoLink = errors.New("no such upload link")

func hash(secret string) string {
	sum := sha256.Sum256([]byte(secret))
	return hex.EncodeToString(sum[:])
}

// Create makes a link for one of the signed-in user's applications and returns
// its secret, which can't be read again, and when it lapses.
func Create(ctx context.Context, db *sql.DB, applicationID uuid.UUID, now time.Time) (string, time.Time, error) {
	userID, err := userctx.From(ctx)
	if err != nil {
		return "", time.Time{}, err
	}
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", time.Time{}, fmt.Errorf("random upload link: %w", err)
	}
	secret := prefix + base64.RawURLEncoding.EncodeToString(b)
	expires := now.Add(Lifetime)
	// The insert reads the application through the user, so another user's id
	// inserts nothing.
	res, err := db.ExecContext(ctx, `
		INSERT INTO upload_links (user_id, application_id, token_hash, expires_at)
		SELECT user_id, id, $3, $4 FROM applications WHERE id = $1 AND user_id = $2`,
		applicationID, userID, hash(secret), expires)
	if err != nil {
		return "", time.Time{}, fmt.Errorf("create upload link: %w", err)
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return "", time.Time{}, apperr.ErrNotFound
	}
	return secret, expires, nil
}

// Redeem saves data as the next resume PDF of the link's application, then the
// link stops working. It needs no signed-in user: the secret names the owner.
// A file that is refused (empty, too big, not a PDF) does not use the link up.
func Redeem(ctx context.Context, db *sql.DB, secret, filename string, data []byte, now time.Time) (documents.PDF, error) {
	if !strings.HasPrefix(secret, prefix) {
		return documents.PDF{}, ErrNoLink
	}
	var linkID, userID, appID uuid.UUID
	// Claiming is one statement, so two requests with the same secret can't both win.
	err := db.QueryRowContext(ctx, `
		-- tenant:exempt the secret's hash is unique across users and names its owner
		UPDATE upload_links SET used_at = $2
		WHERE token_hash = $1 AND used_at IS NULL AND expires_at > $2
		RETURNING id, user_id, application_id`, hash(secret), now).Scan(&linkID, &userID, &appID)
	if errors.Is(err, sql.ErrNoRows) {
		return documents.PDF{}, ErrNoLink
	}
	if err != nil {
		return documents.PDF{}, fmt.Errorf("claim upload link: %w", err)
	}
	pdf, err := documents.AddPDF(userctx.With(ctx, userID), db, appID, filename, data)
	if err != nil {
		if _, bad := apperr.Message(err); bad {
			if _, rerr := db.ExecContext(ctx, `UPDATE upload_links SET used_at = NULL WHERE id = $1 AND user_id = $2`, linkID, userID); rerr != nil {
				return documents.PDF{}, fmt.Errorf("release upload link: %w", rerr)
			}
		}
		return documents.PDF{}, err
	}
	return pdf, nil
}
