package sqlite

import (
	"context"
	"database/sql"
	"strings"

	storepb "github.com/usememos/memos/proto/gen/store"
	"github.com/usememos/memos/store"
)

func (d *DB) UpsertUserSetting(ctx context.Context, upsert *store.UserSetting) (*store.UserSetting, error) {
	stmt := `
		INSERT INTO user_setting (
			user_id, key, value
		)
		VALUES (?, ?, ?)
		ON CONFLICT(user_id, key) DO UPDATE 
		SET value = EXCLUDED.value
	`
	var q dbExecutor = d.db
	if upsert.Key == storepb.UserSetting_TAGS {
		tx, err := d.db.BeginTx(ctx, nil)
		if err != nil {
			return nil, err
		}
		defer tx.Rollback()
		q = tx
	}
	if _, err := q.ExecContext(ctx, stmt, upsert.UserID, upsert.Key.String(), upsert.Value); err != nil {
		return nil, err
	}
	if tx, ok := q.(*sql.Tx); ok {
		if err := invalidateReview(ctx, tx, upsert.UserID, 0); err != nil {
			return nil, err
		}
		if err := tx.Commit(); err != nil {
			return nil, err
		}
	}
	return upsert, nil
}

func (d *DB) CompareAndSetUserSetting(ctx context.Context, tx *sql.Tx, setting *store.UserSetting, previous *string) (bool, error) {
	command := "INSERT INTO user_setting (user_id, key, value) VALUES (?, ?, ?) ON CONFLICT(user_id, key) DO NOTHING"
	args := []any{setting.UserID, setting.Key.String(), setting.Value}
	if previous != nil {
		command = "UPDATE user_setting SET value = ? WHERE user_id = ? AND key = ? AND value = ?"
		args = []any{setting.Value, setting.UserID, setting.Key.String(), *previous}
	}
	var q dbExecutor = d.db
	if tx != nil {
		q = tx
	}
	result, err := q.ExecContext(ctx, command, args...)
	if err != nil {
		return false, err
	}
	count, err := result.RowsAffected()
	return count == 1, err
}

func (d *DB) ListUserSettings(ctx context.Context, tx *sql.Tx, find *store.FindUserSetting) ([]*store.UserSetting, error) {
	where, args := []string{"key <> ?"}, []any{reviewSettingsKey}

	if v := find.Key; v != storepb.UserSetting_KEY_UNSPECIFIED {
		where, args = append(where, "key = ?"), append(args, v.String())
	}
	if v := find.UserID; v != nil {
		where, args = append(where, "user_id = ?"), append(args, *find.UserID)
	}

	query := `
		SELECT
			user_id,
		  key,
			value
		FROM user_setting
		WHERE ` + strings.Join(where, " AND ")
	var q dbExecutor = d.db
	if tx != nil {
		q = tx
	}
	rows, err := q.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	userSettingList := make([]*store.UserSetting, 0)
	for rows.Next() {
		userSetting := &store.UserSetting{}
		var keyString string
		if err := rows.Scan(
			&userSetting.UserID,
			&keyString,
			&userSetting.Value,
		); err != nil {
			return nil, err
		}
		userSetting.Key = storepb.UserSetting_Key(storepb.UserSetting_Key_value[keyString])
		userSettingList = append(userSettingList, userSetting)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	return userSettingList, nil
}

func (d *DB) DeleteUserSettings(ctx context.Context, delete *store.DeleteUserSetting) error {
	where, args := []string{"key <> ?"}, []any{reviewSettingsKey}

	if v := delete.Key; v != storepb.UserSetting_KEY_UNSPECIFIED {
		where, args = append(where, "key = ?"), append(args, v.String())
	}
	if v := delete.UserID; v != nil {
		where, args = append(where, "user_id = ?"), append(args, *v)
	}

	if _, err := d.db.ExecContext(ctx, "DELETE FROM user_setting WHERE "+strings.Join(where, " AND "), args...); err != nil {
		return err
	}
	return nil
}
