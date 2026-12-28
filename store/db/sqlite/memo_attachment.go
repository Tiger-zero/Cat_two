package sqlite

import (
	"context"
	"database/sql"
	"strings"

	"github.com/pkg/errors"
	"google.golang.org/protobuf/encoding/protojson"

	"github.com/usememos/memos/store"
)

// ApplyMemoMutation atomically updates a memo, attachment bindings, and reference relations.
func (d *DB) ApplyMemoMutation(ctx context.Context, mutation *store.MemoMutation) error {
	// BEGIN IMMEDIATE avoids SQLITE_BUSY on deferred write upgrades (issue #6186).
	conn, err := d.db.Conn(ctx)
	if err != nil {
		return errors.Wrap(err, "failed to get database connection")
	}
	defer conn.Close()
	if _, err := conn.ExecContext(ctx, "BEGIN IMMEDIATE"); err != nil {
		return errors.Wrap(err, "failed to begin memo transaction")
	}
	committed := false
	defer func() {
		if !committed {
			_, _ = conn.ExecContext(context.WithoutCancel(ctx), "ROLLBACK")
		}
	}()
	if err := validateSQLiteMemoRelationEndpoints(ctx, conn, mutation); err != nil {
		return err
	}
	if create := mutation.MemoCreate; create != nil {
		if err := validateSQLiteMemoCreate(ctx, conn, create); err != nil {
			return err
		}
		if mutation.CommentContextMemoID != nil {
			if err := authorizeSQLiteMemoComment(ctx, conn, mutation); err != nil {
				return err
			}
		}
		if err := insertSQLiteMemo(ctx, conn, create, mutation.PreservePinned); err != nil {
			return err
		}
		mutation.MemoID = create.ID
		mutation.MemoCreatorID = create.CreatorID
		mutation.ExpectedMemoContent = create.Content
		for _, relation := range mutation.ReferenceRelations {
			if relation != nil {
				relation.MemoID = create.ID
			}
		}
		if err := insertMemoCreationRelation(ctx, conn, mutation); err != nil {
			return err
		}
	}
	policy := mutation.WritePolicy()
	actorUserID := mutation.ActorUserID()
	actorIsAdmin := false
	if policy != nil {
		snapshot, err := validateSQLiteMemoWritePolicy(ctx, conn, mutation.MemoID, policy, mutation.MemoUpdate)
		if err != nil {
			return err
		}
		actorIsAdmin = snapshot.ActorIsAdmin
	}

	var creatorID int32
	var content string
	var revision int64
	if err := conn.QueryRowContext(ctx, `SELECT creator_id, content, revision FROM memo WHERE id = ? AND deleted_ts IS NULL`, mutation.MemoID).Scan(&creatorID, &content, &revision); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return errors.Wrap(store.ErrMemoMutationConflict, "memo no longer exists")
		}
		return errors.Wrap(err, "failed to lock memo")
	}
	if err := mutation.ValidateRevision(revision); err != nil {
		return err
	}
	if creatorID != mutation.MemoCreatorID || content != mutation.ExpectedMemoContent {
		return errors.Wrap(store.ErrMemoMutationConflict, "memo changed while applying mutation")
	}
	removedAttachments, err := listSQLiteAttachmentSnapshots(ctx, conn, mutation.RemovedAttachmentIDs)
	if err != nil {
		return errors.Wrap(err, "failed to read removed attachments")
	}
	if len(removedAttachments) != len(mutation.RemovedAttachmentIDs) {
		return errors.Wrap(store.ErrMemoMutationConflict, "removed attachment no longer exists")
	}
	for _, attachment := range removedAttachments {
		if !store.MemoAttachmentRemovalAllowed(attachment, mutation.MemoID, actorUserID, actorIsAdmin) {
			return errors.Wrap(store.ErrMemoMutationConflict, "attachment is no longer removable from the memo")
		}
	}

	// Restore the old attachment UID and the note together. The memo revision
	// check above also protects against concurrent attachment replacements.
	for _, file := range mutation.RestoredAttachments {
		payload, err := protojson.Marshal(file.Payload)
		if err != nil {
			return err
		}
		result, err := conn.ExecContext(ctx, `UPDATE attachment
			SET filename = ?, type = ?, size = ?, storage_type = ?, reference = ?, blob = NULL, payload = ?
			WHERE id = ? AND uid = ? AND creator_id = ? AND memo_id = ?`,
			file.Filename, file.Type, file.Size, attachmentStorageTypeString(file.StorageType), file.Reference,
			string(payload), file.ID, file.UID, actorUserID, mutation.MemoID)
		if err != nil {
			return err
		}
		if rows, err := result.RowsAffected(); err != nil {
			return err
		} else if rows != 1 {
			return errors.Wrap(store.ErrMemoMutationConflict, "restored attachment is no longer bound to the memo")
		}
	}

	for _, binding := range mutation.Bindings {
		var attachmentCreatorID int32
		var memoID sql.NullInt32
		if err := conn.QueryRowContext(ctx, `SELECT creator_id, memo_id FROM attachment WHERE id = ?`, binding.ID).Scan(&attachmentCreatorID, &memoID); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return errors.Wrapf(store.ErrMemoMutationConflict, "attachment %s no longer exists", binding.UID)
			}
			return errors.Wrap(err, "failed to lock attachment")
		}
		if binding.WasBoundToMemo {
			if !memoID.Valid || memoID.Int32 != mutation.MemoID {
				return errors.Wrapf(store.ErrMemoMutationConflict, "attachment %s is no longer bound to the memo", binding.UID)
			}
		} else if !store.MemoAttachmentBindingOwnerAllowed(attachmentCreatorID, mutation.MemoCreatorID, actorUserID, actorIsAdmin) || memoID.Valid {
			return errors.Wrapf(store.ErrMemoMutationConflict, "attachment %s is no longer available", binding.UID)
		}
		if _, err := conn.ExecContext(ctx, `UPDATE attachment SET memo_id = ?, updated_ts = ? WHERE id = ?`, mutation.MemoID, binding.UpdatedTs, binding.ID); err != nil {
			return errors.Wrap(err, "failed to bind attachment")
		}
	}
	for _, attachment := range removedAttachments {
		result, err := conn.ExecContext(ctx, `DELETE FROM attachment WHERE id = ? AND memo_id = ?`, attachment.ID, mutation.MemoID)
		if err != nil {
			return errors.Wrap(err, "failed to delete removed attachment")
		}
		if rows, err := result.RowsAffected(); err != nil {
			return errors.Wrap(err, "failed to count deleted removed attachment")
		} else if rows != 1 {
			return errors.Wrap(store.ErrMemoMutationConflict, "attachment is no longer bound to the memo")
		}
	}

	if err := store.EnqueueAttachmentStorageCleanup(ctx, conn, removedAttachments, enqueueAttachmentStorageCleanupSQL); err != nil {
		return errors.Wrap(err, "failed to queue removed attachment storage cleanup")
	}

	for _, attachmentID := range mutation.RequiredAttachmentIDs {
		var exists int
		if err := conn.QueryRowContext(ctx, `SELECT 1 FROM attachment WHERE id = ? AND memo_id = ?`, attachmentID, mutation.MemoID).Scan(&exists); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return errors.Wrap(store.ErrMemoMutationConflict, "a referenced attachment is no longer bound to the memo")
			}
			return errors.Wrap(err, "failed to verify referenced attachment")
		}
	}

	if mutation.MemoUpdate != nil {
		if mutation.MemoUpdate.ID != mutation.MemoID {
			return errors.New("memo update target does not match attachment mutation")
		}
		if err := applyMemoUpdate(ctx, conn, mutation.MemoUpdate, mutation.EditsBindings()); err != nil {
			return err
		}
	} else if mutation.MemoCreate == nil && mutation.EditsBindings() {
		if err := bumpMemoRevision(ctx, conn, mutation.MemoID); err != nil {
			return err
		}
	}
	if mutation.ReplaceReferenceRelations {
		if err := replaceMemoReferenceRelations(ctx, conn, mutation.MemoID, mutation.ReferenceRelations); err != nil {
			return err
		}
	}
	if _, err := conn.ExecContext(ctx, "COMMIT"); err != nil {
		return errors.Wrap(err, "failed to commit memo transaction")
	}
	committed = true
	return nil
}

func insertMemoCreationRelation(ctx context.Context, executor memoUpdateExecer, mutation *store.MemoMutation) error {
	target, relationType := mutation.AnnotationTargetID, store.MemoRelationAnnotation
	if mutation.CommentContextMemoID != nil {
		target, relationType = mutation.CommentContextMemoID, store.MemoRelationComment
	}
	if target == nil {
		return nil
	}
	_, err := executor.ExecContext(ctx, `INSERT INTO memo_relation (memo_id, related_memo_id, type) VALUES (?, ?, ?)`,
		mutation.MemoID, *target, relationType)
	return errors.Wrapf(err, "failed to insert %s relation", relationType)
}

func replaceMemoReferenceRelations(ctx context.Context, executor memoUpdateExecer, memoID int32, relations []*store.MemoRelation) error {
	if _, err := executor.ExecContext(ctx, `DELETE FROM memo_relation WHERE memo_id = ? AND type = ?`, memoID, store.MemoRelationReference); err != nil {
		return errors.Wrap(err, "failed to delete memo reference relations")
	}
	for _, relation := range relations {
		if relation == nil || relation.MemoID != memoID || relation.Type != store.MemoRelationReference {
			return errors.New("invalid memo reference relation mutation")
		}
		if _, err := executor.ExecContext(ctx, `
			INSERT INTO memo_relation (memo_id, related_memo_id, type)
			VALUES (?, ?, ?)
			ON CONFLICT(memo_id, related_memo_id, type) DO UPDATE SET type = excluded.type
		`, relation.MemoID, relation.RelatedMemoID, relation.Type); err != nil {
			return errors.Wrap(err, "failed to insert memo reference relation")
		}
	}
	return nil
}

type memoUpdateExecer interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
}

func applyMemoUpdate(ctx context.Context, executor dbExecutor, update *store.UpdateMemo, forceRevision bool) error {
	set, args := []string{}, []any{}
	if v := update.UID; v != nil {
		set, args = append(set, "`uid` = ?"), append(args, *v)
	}
	if v := update.CreatedTs; v != nil {
		set, args = append(set, "`created_ts` = ?"), append(args, *v)
	}
	if v := update.UpdatedTs; v != nil {
		set, args = append(set, "`updated_ts` = ?"), append(args, *v)
	}
	if v := update.Content; v != nil {
		set, args = append(set, "`content` = ?", "`body_digest` = ?"), append(args, *v, update.BodyDigest)
	}
	if v := update.Visibility; v != nil {
		set, args = append(set, "`visibility` = ?"), append(args, *v)
	}
	if v := update.Pinned; v != nil {
		set, args = append(set, "`pinned` = ?"), append(args, *v)
	}
	if v := update.Payload; v != nil {
		payload, err := protojson.Marshal(v)
		if err != nil {
			return errors.Wrap(err, "failed to marshal memo payload")
		}
		set, args = append(set, "`payload` = ?"), append(args, string(payload))
	}
	if len(set) == 0 && !forceRevision && update.ExpectedRevision == nil {
		return nil
	}
	set = append(set, "revision = revision + 1")
	args = append(args, update.ID)
	query := "UPDATE `memo` SET " + strings.Join(set, ", ") + " WHERE `id` = ?"
	if update.ExpectedRevision != nil {
		args = append(args, *update.ExpectedRevision)
		query += " AND `revision` = ?"
	}
	result, err := executor.ExecContext(ctx, query, args...)
	if err != nil {
		return errors.Wrap(err, "failed to update memo")
	}
	if update.ExpectedRevision != nil {
		count, err := result.RowsAffected()
		if err != nil {
			return errors.Wrap(err, "failed to check memo revision")
		}
		if count != 1 {
			return store.ErrMemoRevisionConflict
		}
	}
	if update.Payload != nil || update.CreatedTs != nil {
		return invalidateReview(ctx, executor, 0, update.ID)
	}
	return nil
}

func bumpMemoRevision(ctx context.Context, executor memoUpdateExecer, memoID int32) error {
	_, err := executor.ExecContext(ctx, `UPDATE memo SET revision = revision + 1 WHERE id = ?`, memoID)
	return errors.Wrap(err, "failed to advance memo revision")
}
