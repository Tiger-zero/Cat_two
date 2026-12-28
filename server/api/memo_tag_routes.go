package api

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"slices"
	"strings"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"

	"github.com/usememos/memos/core/memopayload"
	"github.com/usememos/memos/filter"
	markdownparser "github.com/usememos/memos/markdown/parser"
	"github.com/usememos/memos/store"
)

func (s *APIService) registerMemoTagRoutes(mux *http.ServeMux, authorizer *Authorizer) {
	mux.HandleFunc("POST /internal/tags/rename", requireWebSession(authorizer, s.renameMemoTag))
	mux.HandleFunc("POST /internal/tags/normalize", requireWebSession(authorizer, s.normalizeMemoTags))
	mux.HandleFunc("POST /internal/tags/delete", requireWebSession(authorizer, s.deleteMemoTag))
}

func tagPathInput(input string) string {
	tag := strings.TrimSpace(input)
	if markdownparser.ValidTagPath(tag) {
		return tag
	}
	return strings.TrimPrefix(tag, "#")
}

func (s *APIService) renameMemoTag(w http.ResponseWriter, r *http.Request) {
	var request struct {
		OldName string `json:"oldName"`
		NewName string `json:"newName"`
	}
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxGeneralRequestBytes))
	if err := decoder.Decode(&request); err != nil || decoder.Decode(new(any)) != io.EOF {
		writeHTTPStatusError(w, status.Error(codes.InvalidArgument, "expected tag rename request"))
		return
	}
	oldTag := tagPathInput(request.OldName)
	newTag := tagPathInput(request.NewName)
	if !markdownparser.ValidTagPath(oldTag) || !markdownparser.ValidTagPath(newTag) || strings.HasPrefix(newTag, oldTag+"/") {
		writeHTTPStatusError(w, status.Error(codes.InvalidArgument, "enter a valid tag path outside the original branch"))
		return
	}
	s.applyTagEdit(w, r, oldTag, newTag, func(content []byte) (string, error) {
		return s.MarkdownService.RenameTagBranch(content, oldTag, newTag)
	})
}

func (s *APIService) normalizeMemoTags(w http.ResponseWriter, r *http.Request) {
	s.applyTagEdit(w, r, "", "", s.MarkdownService.NormalizeTagWhitespace)
}

func (s *APIService) deleteMemoTag(w http.ResponseWriter, r *http.Request) {
	var request struct {
		TagName string `json:"tagName"`
		Mode    string `json:"mode"`
	}
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxGeneralRequestBytes))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&request); err != nil || decoder.Decode(new(any)) != io.EOF {
		writeHTTPStatusError(w, status.Error(codes.InvalidArgument, "expected tag deletion request"))
		return
	}
	tag := tagPathInput(request.TagName)
	if !markdownparser.ValidTagPath(tag) {
		writeHTTPStatusError(w, status.Error(codes.InvalidArgument, "enter a valid tag path"))
		return
	}
	switch request.Mode {
	case "remove":
		s.applyTagEdit(w, r, tag, "", func(content []byte) (string, error) {
			return s.MarkdownService.RemoveTagBranch(content, tag)
		})
	case "trash":
		s.applyTagMutation(w, r, tag, "", func(userID int32, _ store.ReviewTagCheck) (int, error) {
			return s.trashOwnTaggedMemos(r.Context(), userID, filter.TagBranchExpression(tag))
		})
	default:
		writeHTTPStatusError(w, status.Error(codes.InvalidArgument, "choose remove or trash for tag deletion"))
	}
}

func (s *APIService) applyTagEdit(w http.ResponseWriter, r *http.Request, from, to string, edit func([]byte) (string, error)) {
	var match string
	if from != "" {
		match = filter.TagBranchExpression(from)
	}
	s.applyTagMutation(w, r, from, to, func(userID int32, check store.ReviewTagCheck) (int, error) {
		return s.editOwnMemoTags(r.Context(), userID, match, edit, check)
	})
}

func (s *APIService) applyTagMutation(w http.ResponseWriter, r *http.Request, from, to string, mutate func(int32, store.ReviewTagCheck) (int, error)) {
	ctx := r.Context()
	user, err := s.fetchCurrentUser(ctx)
	if err != nil {
		writeHTTPStatusError(w, status.Error(codes.Internal, "failed to get user"))
		return
	}
	if user == nil {
		writeHTTPStatusError(w, status.Error(codes.Unauthenticated, "authentication required"))
		return
	}
	count, err := s.Store.WithReviewTagEdit(ctx, user.ID, from, to, func(check store.ReviewTagCheck) (int, error) {
		return mutate(user.ID, check)
	})
	if count > 0 {
		s.SSEHub.publishMemoChanged()
	} else if err != nil {
		// A failed edit can pause review rules before the first memo changes.
		s.SSEHub.publishReviewChanged()
	}
	if err != nil {
		writeHTTPStatusError(w, mapMemoWriteError(err, "failed to edit tags"))
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]int{"updatedCount": count})
}

func (s *APIService) trashOwnTaggedMemos(ctx context.Context, userID int32, filter string) (int, error) {
	memos, err := s.Store.ListMemos(ctx, &store.FindMemo{
		CreatorID: &userID, Filters: []string{filter}, ExcludeContent: true, ExcludeComments: true,
	})
	if err != nil {
		return 0, err
	}
	now := time.Now().Unix()
	for index, memo := range memos {
		_, err := s.Store.ApplyMemoTrash(ctx, &store.MemoTrashMutation{
			MemoID: memo.ID, ActorUserID: userID, Action: store.MemoTrashMove, NowTs: now, ExpectedRevision: &memo.Revision,
		})
		if err != nil {
			return index, err
		}
	}
	return len(memos), nil
}

func (s *APIService) editOwnMemoTags(ctx context.Context, userID int32, filter string, edit func([]byte) (string, error), check store.ReviewTagCheck) (int, error) {
	find := &store.FindMemo{CreatorID: &userID, ExcludeContent: true}
	if filter != "" {
		find.Filters = []string{filter}
	}
	// Snapshot identifiers before any writes change the matching tags.
	matches, err := s.Store.ListMemos(ctx, find)
	if err != nil {
		return 0, err
	}
	ids := make([]int32, 0, len(matches))
	for _, memo := range matches {
		ids = append(ids, memo.ID)
	}
	count := 0
	for chunk := range slices.Chunk(ids, 64) {
		memos, err := s.Store.ListMemos(ctx, &store.FindMemo{CreatorID: &userID, IDList: chunk})
		if err != nil {
			return count, err
		}
		for _, memo := range memos {
			updated, err := s.editMemoTags(ctx, memo, edit, check)
			if err != nil {
				return count, err
			}
			if updated {
				count++
			}
		}
	}
	return count, nil
}

func (s *APIService) editMemoTags(ctx context.Context, memo *store.Memo, edit func([]byte) (string, error), check store.ReviewTagCheck) (bool, error) {
	updatedContent, err := edit([]byte(memo.Content))
	if err != nil {
		return false, err
	}
	if updatedContent == memo.Content {
		return false, nil
	}
	next := *memo
	next.Content = updatedContent
	next.Payload = proto.CloneOf(memo.Payload)
	if err := memopayload.RebuildMemoPayload(ctx, &next, s.MarkdownService); err != nil {
		return false, err
	}
	if err := check(memo.Payload.GetTags(), next.Payload.GetTags()); err != nil {
		return false, err
	}
	err = s.Store.ApplyMemoMutation(ctx, &store.MemoMutation{
		MemoID:              memo.ID,
		MemoCreatorID:       memo.CreatorID,
		ExpectedMemoContent: memo.Content,
		ExpectedRevision:    &memo.Revision,
		MemoUpdate:          &store.UpdateMemo{ID: memo.ID, Content: &next.Content, Payload: next.Payload, UpdatedTs: &memo.UpdatedTs},
		Policy:              &store.MemoWritePolicy{ActorUserID: memo.CreatorID},
	})
	return err == nil, err
}
