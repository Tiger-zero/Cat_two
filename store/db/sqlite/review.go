package sqlite

import (
	"context"
	"database/sql"
	"time"

	"github.com/pkg/errors"
	"google.golang.org/protobuf/encoding/protojson"

	storepb "github.com/usememos/memos/proto/gen/store"
	"github.com/usememos/memos/store"
)

const reviewInvalid = 3

// ListReviewMemos reads all candidates only on first open.
func (d *DB) ListReviewMemos(ctx context.Context, owner int32) (map[int32]store.ReviewMemo, error) {
	return reviewMemos(ctx, d.db, owner, "")
}

// If roots is supplied, load only those IDs and their annotation sources.
// UNION terminates cycles. Keep edges to absent sources to fail closed.
func reviewMemos(ctx context.Context, tx dbExecutor, owner int32, roots string, rootArgs ...any) (map[int32]store.ReviewMemo, error) {
	where, args := activeTopLevelMemos(owner)
	query := `SELECT memo.id,memo.uid,memo.created_ts,memo.payload -> '$.tags',a.related_memo_id
	FROM memo LEFT JOIN memo_relation AS a ON a.memo_id=memo.id AND a.type='ANNOTATION'
	WHERE ` + where
	if roots != "" {
		query += ` AND memo.id IN (
			WITH RECURSIVE sources(id) AS (
				` + roots + `
				UNION SELECT r.related_memo_id FROM memo_relation r JOIN sources s ON r.memo_id=s.id WHERE r.type='ANNOTATION'
			) SELECT id FROM sources)`
		args = append(args, rootArgs...)
	}
	rows, err := tx.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	memos := make(map[int32]store.ReviewMemo)
	for rows.Next() {
		var id int32
		var memo store.ReviewMemo
		var encoded []byte
		if err := rows.Scan(&id, &memo.UID, &memo.CreatedTs, &encoded, &memo.SourceID); err != nil {
			return nil, err
		}
		if _, duplicate := memos[id]; duplicate {
			return nil, errors.New("ambiguous annotation source")
		}
		memo.Tags, err = store.DecodeMemoTags(encoded)
		if err != nil {
			return nil, err
		}
		memos[id] = memo
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return memos, nil
}

// ReviewHistory counts an appearance even if the card was later invalidated.
func (d *DB) ReviewHistory(ctx context.Context, owner int32, today time.Time) (map[string]time.Time, error) {
	rows, err := d.db.QueryContext(ctx, `SELECT m.uid,MAX(i.day) FROM review_item i
	JOIN memo m ON m.id=i.memo_id AND m.creator_id=i.user_id
	WHERE i.user_id=? AND i.day>=? AND i.day<? GROUP BY i.memo_id`, owner, today.AddDate(0, 0, -7).Format(time.DateOnly), today.Format(time.DateOnly))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	history := make(map[string]time.Time)
	for rows.Next() {
		var uid, day string
		if err := rows.Scan(&uid, &day); err != nil {
			return nil, err
		}
		last, err := time.ParseInLocation(time.DateOnly, day, today.Location())
		if err != nil {
			return nil, err
		}
		history[uid] = last
	}
	return history, rows.Err()
}

// ApplyReviewTx runs with SQLite's immediate write lock. A losing opener reads
// the original order, including an empty batch, without inserting more rows.
func (*DB) ApplyReviewTx(ctx context.Context, tx *sql.Tx, req *store.ReviewMutation) (*store.ReviewDay, error) {
	return applyReview(ctx, tx, req)
}

func applyReview(ctx context.Context, tx dbExecutor, req *store.ReviewMutation) (*store.ReviewDay, error) {
	if _, err := requireSQLiteActiveMemoActor(ctx, tx, req.UserID); err != nil {
		return nil, err
	}
	batch := &store.ReviewDay{Day: req.Today.Format(time.DateOnly)}
	err := tx.QueryRowContext(ctx, "SELECT version FROM review_day WHERE user_id=? AND day=?", req.UserID, batch.Day).Scan(&batch.Version)
	creating := errors.Is(err, sql.ErrNoRows)
	if err != nil && !creating {
		return nil, err
	}
	if creating && req.Candidates == nil {
		return nil, nil
	}
	settings, err := readReviewSettings(ctx, tx, req.UserID, batch.Day)
	if err != nil {
		return nil, err
	}
	if settings.NeedsReview {
		return nil, store.ErrReviewPrivacy
	}
	var scope *store.ReviewRule
	if creating {
		if req.RuleVersion != settings.Version {
			return nil, store.ErrMemoRevisionConflict
		}
		scope = &settings.Current
		if len(req.Candidates) > int(scope.Count) {
			return nil, store.ErrInvalidReviewRule
		}
		if err := createReview(ctx, tx, req, batch.Day); err != nil {
			return nil, err
		}
		batch.Version = 1
		batch.Changed = true
	}
	if err := refreshReview(ctx, tx, req, batch, settings, scope); err != nil {
		return nil, err
	}
	return batch, nil
}

func createReview(ctx context.Context, tx dbExecutor, req *store.ReviewMutation, day string) error {
	oldest := req.Today.AddDate(0, 0, -29).Format(time.DateOnly)
	for _, stmt := range []string{"DELETE FROM review_item WHERE user_id=? AND day<?", "DELETE FROM review_day WHERE user_id=? AND day<?"} {
		if _, err := tx.ExecContext(ctx, stmt, req.UserID, oldest); err != nil {
			return err
		}
	}
	if _, err := tx.ExecContext(ctx, "INSERT INTO review_day(user_id,day) VALUES(?,?)", req.UserID, day); err != nil {
		return err
	}
	for i, uid := range req.Candidates {
		if _, err := tx.ExecContext(ctx, `INSERT INTO review_item(user_id,day,position,memo_id)
			SELECT creator_id,?,?,id FROM memo WHERE creator_id=? AND uid=?`, day, i, req.UserID, uid); err != nil {
			return err
		}
	}
	return nil
}

type reviewRow struct {
	id, state int32
}

func reviewRows(ctx context.Context, tx dbExecutor, owner int32, day string) ([]reviewRow, error) {
	rows, err := tx.QueryContext(ctx, `SELECT memo_id,state FROM review_item WHERE user_id=? AND day=? AND state<>3 ORDER BY position`, owner, day)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var result []reviewRow
	for rows.Next() {
		var row reviewRow
		if err := rows.Scan(&row.id, &row.state); err != nil {
			return nil, err
		}
		result = append(result, row)
	}
	return result, rows.Err()
}

func reviewEligibility(ctx context.Context, tx dbExecutor, owner int32, memos map[int32]store.ReviewMemo, cutoff time.Time, scope *store.ReviewRule, never []string) (func(int32) bool, error) {
	var raw []byte
	err := tx.QueryRowContext(ctx, `SELECT value FROM user_setting WHERE user_id=? AND key='TAGS'`, owner).Scan(&raw)
	tags := &storepb.TagsUserSetting{}
	if err == nil {
		if err := protojson.Unmarshal(raw, tags); err != nil {
			return nil, store.ErrReviewPrivacy
		}
	} else if !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	return store.ReviewEligibility(tags, memos, cutoff, scope, never)
}

// refreshReview is also called within mutations. A transient privacy change
// therefore survives undo, even if no client read the intermediate state.
func refreshReview(ctx context.Context, tx dbExecutor, req *store.ReviewMutation, batch *store.ReviewDay, settings *store.ReviewSettings, scope *store.ReviewRule) error {
	owner, day := req.UserID, batch.Day
	rows, err := reviewRows(ctx, tx, owner, day)
	if err != nil || len(rows) == 0 {
		return err
	}
	memos, err := reviewMemos(ctx, tx, owner, "SELECT memo_id FROM review_item WHERE user_id=? AND day=? AND state<>3", owner, day)
	if err != nil {
		return err
	}
	var eligible func(int32) bool
	if settings != nil {
		eligible, err = reviewEligibility(ctx, tx, owner, memos, req.Today, scope, settings.Never)
		if err != nil && !errors.Is(err, store.ErrReviewPrivacy) {
			return err
		}
	}
	changed, invalidated := false, false
	for _, row := range rows {
		uid := memos[row.id].UID
		state := row.state
		if eligible == nil || !eligible(row.id) {
			state = reviewInvalid
			invalidated = true
		} else if uid == req.UID && req.State > state {
			state = req.State
		}
		if state != row.state {
			if _, err := tx.ExecContext(ctx, `UPDATE review_item SET state=?,processed_ts=? WHERE user_id=? AND day=? AND memo_id=?`, state, req.NowTs, owner, day, row.id); err != nil {
				return err
			}
			changed = true
		}
		if state != reviewInvalid && uid == req.UID && req.State == 0 {
			if source := memos[row.id].SourceID; source != nil {
				batch.SourceUID = memos[*source].UID
			}
			// Prior selections, including later invalidations, remain fixed during this day.
			err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM review_item
				WHERE user_id=? AND memo_id=? AND day>=date(?,'-7 days') AND day<?)`,
				owner, row.id, day, day).Scan(&batch.RecentlySelected)
			if err != nil {
				return err
			}
		}
		if state != reviewInvalid {
			batch.Items = append(batch.Items, store.ReviewEntry{UID: uid, State: state})
		}
	}
	if changed {
		batch.ProgressOnly = !invalidated
		batch.Changed = true
		return tx.QueryRowContext(ctx, `UPDATE review_day SET version=version+1 WHERE user_id=? AND day=? RETURNING version`, owner, day).Scan(&batch.Version)
	}
	return nil
}

// invalidateReview reuses the read check inside the transaction changing the
// card or its owner's settings. Never create a batch from the write path.
func invalidateReview(ctx context.Context, tx dbExecutor, owner, memoID int32) error {
	now := time.Now()
	req := store.ReviewMutation{Today: store.ReviewMidnight(now), NowTs: now.Unix()}
	batch := store.ReviewDay{Day: req.Today.Format(time.DateOnly)}
	err := tx.QueryRowContext(ctx, `SELECT user_id FROM review_day WHERE day=? AND user_id=
		COALESCE(NULLIF(?,0),(SELECT creator_id FROM memo WHERE id=?))`, batch.Day, owner, memoID).Scan(&req.UserID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	settings, err := readReviewSettings(ctx, tx, req.UserID, batch.Day)
	if err != nil && !errors.Is(err, store.ErrReviewPrivacy) {
		return err
	}
	// Unreadable settings invalidate cards without preventing a note edit.
	return refreshReview(ctx, tx, &req, &batch, settings, nil)
}
