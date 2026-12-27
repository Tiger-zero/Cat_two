package sqlite

import (
	"context"
	"database/sql"
	"fmt"
	"strings"

	"github.com/pkg/errors"
	"google.golang.org/protobuf/encoding/protojson"

	"github.com/usememos/memos/filter"
	storepb "github.com/usememos/memos/proto/gen/store"
	"github.com/usememos/memos/store"
)

func (d *DB) CreateMemo(ctx context.Context, create *store.Memo) (*store.Memo, error) {
	tx, err := d.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	if err := validateSQLiteMemoCreate(ctx, tx, create); err != nil {
		return nil, err
	}
	if err := insertSQLiteMemo(ctx, tx, create, false); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return create, nil
}

func insertSQLiteMemo(ctx context.Context, tx dbExecutor, create *store.Memo, preservePinned bool) error {
	fields := []string{"`uid`", "`creator_id`", "`content`", "`body_digest`", "`visibility`", "`payload`", "`creation_request_digest`"}
	placeholder := []string{"?", "?", "?", "?", "?", "?", "?"}
	payload := "{}"
	if create.Payload != nil {
		payloadBytes, err := protojson.Marshal(create.Payload)
		if err != nil {
			return err
		}
		payload = string(payloadBytes)
	}
	args := []any{create.UID, create.CreatorID, create.Content, create.BodyDigest, create.Visibility, payload, create.CreationRequestDigest}

	if preservePinned {
		fields = append(fields, "`pinned`")
		placeholder = append(placeholder, "?")
		args = append(args, create.Pinned)
	}

	// Add custom timestamps if provided
	if create.CreatedTs != 0 {
		fields = append(fields, "`created_ts`")
		placeholder = append(placeholder, "?")
		args = append(args, create.CreatedTs)
	}
	if create.UpdatedTs != 0 {
		fields = append(fields, "`updated_ts`")
		placeholder = append(placeholder, "?")
		args = append(args, create.UpdatedTs)
	}

	stmt := "INSERT INTO `memo` (" + strings.Join(fields, ", ") + ") VALUES (" + strings.Join(placeholder, ", ") + ") RETURNING `id`, `created_ts`, `updated_ts`, `revision`"
	if err := tx.QueryRowContext(ctx, stmt, args...).Scan(
		&create.ID,
		&create.CreatedTs,
		&create.UpdatedTs,
		&create.Revision,
	); err != nil {
		return err
	}
	return nil
}

func validateSQLiteMemoCreate(ctx context.Context, tx dbExecutor, create *store.Memo) error {
	_, err := requireSQLiteActiveMemoActor(ctx, tx, create.CreatorID)
	return err
}

const topLevelMemoPredicate = `NOT EXISTS (
	SELECT 1 FROM memo_relation AS comment_relation
	WHERE comment_relation.memo_id = memo.id AND comment_relation.type = 'COMMENT'
)`

func (d *DB) ListMemos(ctx context.Context, find *store.FindMemo) ([]*store.Memo, error) {
	where, args := []string{"1 = 1"}, []any{}

	if err := filter.AppendProgramCondition(find.PreparedFilter, &where, &args); err != nil {
		return nil, err
	}
	if len(find.Filters) > 0 {
		engine, err := filter.DefaultEngine()
		if err != nil {
			return nil, err
		}
		if err := filter.AppendConditions(ctx, engine, find.Filters, &where, &args); err != nil {
			return nil, err
		}
	}
	if v := find.ID; v != nil {
		where, args = append(where, "`memo`.`id` = ?"), append(args, *v)
	}
	if len(find.IDList) > 0 {
		placeholders := make([]string, 0, len(find.IDList))
		for range find.IDList {
			placeholders = append(placeholders, "?")
		}
		where = append(where, "`memo`.`id` IN ("+strings.Join(placeholders, ",")+")")
		for _, id := range find.IDList {
			args = append(args, id)
		}
	}
	if v := find.UID; v != nil {
		where, args = append(where, "`memo`.`uid` = ?"), append(args, *v)
	}
	if len(find.UIDList) > 0 {
		placeholders := make([]string, 0, len(find.UIDList))
		for range find.UIDList {
			placeholders = append(placeholders, "?")
		}
		where = append(where, "`memo`.`uid` IN ("+strings.Join(placeholders, ",")+")")
		for _, uid := range find.UIDList {
			args = append(args, uid)
		}
	}
	if v := find.CreatorID; v != nil {
		where, args = append(where, "`memo`.`creator_id` = ?"), append(args, *v)
	}
	switch find.Trash {
	case store.MemoTrashOnly:
		where = append(where, "memo.deleted_ts IS NOT NULL AND "+memoTrashRootPredicate)
	case store.MemoTrashInclude:
		// A deleted row still owns its UID until the recycle bin expires.
	default:
		where = append(where, "memo.deleted_ts IS NULL")
	}
	if v := find.DeletedAfterTs; v != nil {
		where, args = append(where, "memo.deleted_ts > ?"), append(args, *v)
	}
	if v := find.DeletedThroughTs; v != nil {
		where, args = append(where, "memo.deleted_ts <= ?"), append(args, *v)
	}
	if v := find.VisibilityList; len(v) != 0 {
		placeholder := []string{}
		for _, visibility := range v {
			placeholder = append(placeholder, "?")
			args = append(args, visibility.String())
		}
		where = append(where, fmt.Sprintf("`memo`.`visibility` IN (%s)", strings.Join(placeholder, ",")))
	}
	if v := find.CommentContextMemoID; v != nil {
		where, args = append(where, `EXISTS (
			SELECT 1 FROM memo_relation AS comment_context
			WHERE comment_context.memo_id = memo.id
				AND comment_context.related_memo_id = ?
				AND comment_context.type = 'COMMENT'
		)`), append(args, *v)
	}
	if id := find.AnnotationTargetID; id != nil {
		where = append(where, `memo.id IN (SELECT memo_id FROM memo_relation WHERE related_memo_id = ? AND type = 'ANNOTATION')`)
		args = append(args, *id)
	}
	if access := find.Access; access != nil {
		where = append(where, sqliteMemoAccessPredicate(access, "`memo`", &args))
	}
	if find.ExcludeComments {
		where = append(where, topLevelMemoPredicate)
	}

	order := "DESC"
	if find.OrderByTimeAsc {
		order = "ASC"
	}
	orderBy := []string{}
	if find.OrderByPinned {
		orderBy = append(orderBy, "`pinned` DESC")
	}
	if find.Trash == store.MemoTrashOnly {
		orderBy = append(orderBy, "memo.deleted_ts "+order)
	} else if find.OrderByUpdatedTs {
		orderBy = append(orderBy, "`updated_ts` "+order)
	} else {
		orderBy = append(orderBy, "`created_ts` "+order)
	}
	// Add id as final tie-breaker
	orderBy = append(orderBy, "`id` DESC")
	fields := []string{
		"`memo`.`id` AS `id`",
		"`memo`.`uid` AS `uid`",
		"`memo`.`creator_id` AS `creator_id`",
		"`memo`.`created_ts` AS `created_ts`",
		"`memo`.`updated_ts` AS `updated_ts`",
		"`memo`.`visibility` AS `visibility`",
		"`memo`.`pinned` AS `pinned`",
		"`memo`.`payload` AS `payload`",
		"`memo`.`deleted_ts` AS `deleted_ts`",
		`(SELECT parent_memo.uid
			FROM memo_relation AS parent_relation
			JOIN memo AS parent_memo ON parent_memo.id = parent_relation.related_memo_id
			WHERE parent_relation.memo_id = memo.id AND parent_relation.type = 'COMMENT'
			ORDER BY parent_memo.id LIMIT 1) AS parent_uid`,
		// Visit only this target's indexed edges before checking annotation ownership and trash.
		`(SELECT COUNT(*) FROM memo_relation AS annotation_edge
			CROSS JOIN memo AS annotation ON annotation.id = annotation_edge.memo_id
			WHERE annotation_edge.related_memo_id = memo.id AND annotation_edge.type = 'ANNOTATION'
				AND annotation.deleted_ts IS NULL AND annotation.creator_id = memo.creator_id) AS annotation_count`,
	}
	fields = append(fields, "`memo`.`revision`", "`memo`.`creation_request_digest`")
	if find.IncludeContentSize {
		fields = append(fields, "length(CAST(`memo`.`content` AS BLOB))")
	}
	if find.IncludeContentPreview {
		fields = append(fields, "substr(memo.content, 1, 1024)")
	}
	checkContentBudget := !find.ExcludeContent && find.MaxTotalContentBytes > 0 && find.Limit == nil
	if !find.ExcludeContent {
		readLegacyBody := "`memo`.`body_digest` = ''"
		if checkContentBudget {
			// An unpaged batch can decide its total using the search projection
			// and reject it before opening Markdown files or reading legacy bodies.
			const totalBytes = "SUM(length(CAST(`memo`.`content` AS BLOB))) OVER ()"
			fields = append(fields, totalBytes)
			readLegacyBody += " AND " + totalBytes + " <= ?"
			args = append([]any{find.MaxTotalContentBytes}, args...)
		}
		fields = append(fields, "CASE WHEN "+readLegacyBody+" THEN `memo`.`content` ELSE '' END", "`memo`.`body_digest`")
	}

	query := "SELECT " + strings.Join(fields, ", ") + " FROM `memo` " +
		"LEFT JOIN `user` AS `memo_creator` ON `memo`.`creator_id` = `memo_creator`.`id` " +
		"WHERE " + strings.Join(where, " AND ") + " " +
		"ORDER BY " + strings.Join(orderBy, ", ")
	if find.Limit != nil {
		query = fmt.Sprintf("%s LIMIT %d", query, *find.Limit)
		if find.Offset != nil {
			query = fmt.Sprintf("%s OFFSET %d", query, *find.Offset)
		}
	}

	rows, err := d.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	list := make([]*store.Memo, 0)
	for rows.Next() {
		var memo store.Memo
		var payloadBytes []byte
		var totalContentBytes int64
		dests := []any{
			&memo.ID,
			&memo.UID,
			&memo.CreatorID,
			&memo.CreatedTs,
			&memo.UpdatedTs,
			&memo.Visibility,
			&memo.Pinned,
			&payloadBytes,
			&memo.DeletedTs,
			&memo.ParentUID,
			&memo.AnnotationCount,
			&memo.Revision,
			&memo.CreationRequestDigest,
		}
		if find.IncludeContentSize {
			dests = append(dests, &memo.ContentSizeBytes)
		}
		if find.IncludeContentPreview {
			dests = append(dests, &memo.ContentPreview)
		}
		if checkContentBudget {
			dests = append(dests, &totalContentBytes)
		}
		if !find.ExcludeContent {
			dests = append(dests, &memo.Content, &memo.BodyDigest)
		}
		if err := rows.Scan(dests...); err != nil {
			return nil, err
		}
		if checkContentBudget && totalContentBytes > int64(find.MaxTotalContentBytes) {
			return nil, store.ErrMemoContentBudgetExceeded
		}
		payload := &storepb.MemoPayload{}
		if err := protojsonUnmarshaler.Unmarshal(payloadBytes, payload); err != nil {
			return nil, errors.Wrap(err, "failed to unmarshal payload")
		}
		memo.Payload = payload
		list = append(list, &memo)
	}

	if err := rows.Err(); err != nil {
		return nil, err
	}

	return list, nil
}

func activeTopLevelMemos(creatorID int32) (string, []any) {
	var args []any
	owner := sqliteMemoAccessPredicate(&store.MemoAccessScope{UserID: &creatorID}, "memo", &args)
	return owner + " AND " + topLevelMemoPredicate, args
}

func (d *DB) QueryActiveMemoTags(ctx context.Context, creatorID int32) (*sql.Rows, error) {
	where, args := activeTopLevelMemos(creatorID)
	return d.db.QueryContext(ctx, `SELECT memo.payload -> '$.tags' FROM memo WHERE `+where, args...)
}

// QueryReviewMemos preserves the annotation edge even if its source is unreadable.
func (d *DB) QueryReviewMemos(ctx context.Context, creatorID int32) (*sql.Rows, error) {
	where, args := activeTopLevelMemos(creatorID)
	return d.db.QueryContext(ctx, `SELECT memo.id, memo.uid, memo.created_ts, memo.payload -> '$.tags', a.related_memo_id
		FROM memo LEFT JOIN memo_relation AS a ON a.memo_id = memo.id AND a.type = 'ANNOTATION'
		WHERE `+where, args...)
}

// CountUserMemos counts all memos owned by the user, including comments and trashed notes.
func (d *DB) CountUserMemos(ctx context.Context, creatorID int32) (int64, error) {
	stmt := `SELECT COUNT(*) FROM memo WHERE creator_id = ?`
	var count int64
	if err := d.db.QueryRowContext(ctx, stmt, creatorID).Scan(&count); err != nil {
		return 0, errors.Wrap(err, "failed to count user memos")
	}
	return count, nil
}

func (d *DB) UpdateMemo(ctx context.Context, update *store.UpdateMemo) error {
	if update.Policy == nil {
		return applyMemoUpdate(ctx, d.db, update, false)
	}
	tx, err := d.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := validateSQLiteMemoWritePolicy(ctx, tx, update.ID, update.Policy, update); err != nil {
		return err
	}
	if err := applyMemoUpdate(ctx, tx, update, false); err != nil {
		return err
	}
	return tx.Commit()
}

func (d *DB) DeleteMemo(ctx context.Context, delete *store.DeleteMemo) error {
	tx, err := d.db.BeginTx(ctx, nil)
	if err != nil {
		return errors.Wrap(err, "failed to start memo delete transaction")
	}
	defer func() {
		_ = tx.Rollback()
	}()

	if _, err := tx.ExecContext(ctx, "DELETE FROM `memo` WHERE `id` = ?", delete.ID); err != nil {
		return errors.Wrap(err, "failed to delete memo")
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM `reaction` WHERE `memo_id` = ?", delete.ID); err != nil {
		return errors.Wrap(err, "failed to delete memo reactions")
	}
	if err := tx.Commit(); err != nil {
		return errors.Wrap(err, "failed to commit memo delete transaction")
	}
	return nil
}

// RefreshMemoDerivedPayload sets the payload's tags and property while the
// content is unchanged; JSON_SET keeps every other payload key.
func (d *DB) RefreshMemoDerivedPayload(ctx context.Context, refresh *store.RefreshMemoDerivedPayload) error {
	tags, property, err := refresh.JSON()
	if err != nil {
		return err
	}
	if _, err := d.db.ExecContext(ctx,
		"UPDATE `memo` SET `payload` = JSON_SET(COALESCE(NULLIF(`payload`, ''), '{}'), '$.tags', JSON(?), '$.property', JSON(?)) WHERE `id` = ? AND `content` = ?",
		tags, property, refresh.ID, refresh.Content,
	); err != nil {
		return errors.Wrap(err, "failed to refresh memo payload")
	}
	return nil
}
