package sqlite

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"io"
	"time"

	"github.com/pkg/errors"

	"github.com/usememos/memos/store"
)

// Only the review endpoints may read or mutate these versioned settings.
const reviewSettingsKey = "DAILY_REVIEW"

func readReviewSettings(ctx context.Context, q dbExecutor, owner int32, day string) (*store.ReviewSettings, error) {
	var raw []byte
	err := q.QueryRowContext(ctx, "SELECT value FROM user_setting WHERE user_id=? AND key=?", owner, reviewSettingsKey).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return &store.ReviewSettings{Version: 1, Current: store.ReviewRule{Count: 8}}, nil
	}
	if err != nil {
		return nil, err
	}
	var settings store.ReviewSettings
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&settings) != nil || decoder.Decode(new(any)) != io.EOF || settings.Resolve(day) != nil {
		return nil, store.ErrReviewPrivacy
	}
	return &settings, nil
}

// GetReviewSettings checks batch existence under the same lock used to save.
func (d *DB) GetReviewSettings(ctx context.Context, tx *sql.Tx, owner int32, day string) (*store.ReviewSettings, bool, error) {
	var q dbExecutor = d.db
	if tx != nil {
		q = tx
	}
	if _, err := requireSQLiteActiveMemoActor(ctx, q, owner); err != nil {
		return nil, false, err
	}
	var exists bool
	if tx != nil {
		if err := tx.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM review_day WHERE user_id=? AND day=?)", owner, day).Scan(&exists); err != nil {
			return nil, false, err
		}
	}
	settings, err := readReviewSettings(ctx, q, owner, day)
	return settings, exists, err
}

// SaveReviewSettingsTx invalidates sensitive entries before releasing the lock.
func (*DB) SaveReviewSettingsTx(ctx context.Context, tx *sql.Tx, owner int32, now time.Time, settings *store.ReviewSettings) error {
	raw, err := json.Marshal(settings)
	if err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO user_setting(user_id,key,value) VALUES(?,?,?) ON CONFLICT(user_id,key) DO UPDATE SET value=excluded.value`, owner, reviewSettingsKey, string(raw)); err != nil {
		return err
	}
	req := store.ReviewMutation{UserID: owner, Today: store.ReviewMidnight(now), NowTs: now.Unix()}
	batch := store.ReviewDay{Day: req.Today.Format(time.DateOnly)}
	return refreshReview(ctx, tx, &req, &batch, settings, nil)
}
