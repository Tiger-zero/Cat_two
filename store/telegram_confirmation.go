package store

import "context"

// TelegramConfirmations tracks acknowledgements after a note is durably saved.
// Rows contain delivery identifiers and timing only, never tokens or note text.
type TelegramConfirmations interface {
	QueueTelegramConfirmation(ctx context.Context, bot string, chat, update, message int64) error
	NextTelegramConfirmation(ctx context.Context, bot string, chat int64) (*TelegramConfirmation, error)
	SetTelegramConfirmationDue(ctx context.Context, bot string, chat, update, due int64) error
	PruneTelegramConfirmations(ctx context.Context, completedBefore int64) error
}

type TelegramConfirmation struct {
	UpdateID, MessageID, DueMillis int64
}
