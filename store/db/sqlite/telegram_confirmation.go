package sqlite

import (
	"context"
	"database/sql"
	"errors"

	"github.com/usememos/memos/store"
)

func (d *DB) QueueTelegramConfirmation(ctx context.Context, bot string, chat, update, message int64) error {
	_, err := d.db.ExecContext(ctx, `INSERT INTO telegram_confirmation(bot_id, chat_id, update_id, message_id, due_ts)
		VALUES (?, ?, ?, ?, 1) ON CONFLICT(bot_id, chat_id, update_id) DO NOTHING`, bot, chat, update, message)
	return err
}

func (d *DB) NextTelegramConfirmation(ctx context.Context, bot string, chat int64) (*store.TelegramConfirmation, error) {
	var delivery store.TelegramConfirmation
	// A Telegram rate-limit deadline takes precedence over all new replies in the same chat.
	err := d.db.QueryRowContext(ctx, `SELECT update_id, message_id, due_ts FROM telegram_confirmation
		WHERE bot_id = ? AND chat_id = ? AND due_ts > 0 ORDER BY due_ts DESC, update_id ASC LIMIT 1`, bot, chat).
		Scan(&delivery.UpdateID, &delivery.MessageID, &delivery.DueMillis)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return &delivery, err
}

func (d *DB) SetTelegramConfirmationDue(ctx context.Context, bot string, chat, update, due int64) error {
	_, err := d.db.ExecContext(ctx, "UPDATE telegram_confirmation SET due_ts = ? WHERE bot_id = ? AND chat_id = ? AND update_id = ?", due, bot, chat, update)
	return err
}

func (d *DB) PruneTelegramConfirmations(ctx context.Context, completedBefore int64) error {
	_, err := d.db.ExecContext(ctx, "DELETE FROM telegram_confirmation WHERE due_ts < 0 AND due_ts > ?", -completedBefore)
	return err
}
