package api

import (
	"context"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/pkg/errors"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"

	"github.com/usememos/memos/filter"
	apipb "github.com/usememos/memos/proto/gen/api"
	"github.com/usememos/memos/store"
)

var errLongMemoFilter = errors.Errorf("filter exceeds %d code points", filter.MaxExpressionSize)

func applyMemoSearch(ctx context.Context, request *apipb.ListMemosRequest, find *store.FindMemo) error {
	search, err := MemoSearchFilter(request.Search)
	if err != nil {
		return status.Error(codes.InvalidArgument, err.Error())
	}
	raw := request.Filter
	if utf8.RuneCountInString(raw)+utf8.RuneCountInString(search) > filter.MaxExpressionSize {
		return status.Error(codes.InvalidArgument, errLongMemoFilter.Error())
	}
	// Let SQLite intersect independently compiled filters. A legacy CEL
	// expression (including comments or ORs) cannot escape its group.
	if raw != "" {
		find.PreparedFilter, err = prepareMemoFilter(ctx, raw)
		if err != nil {
			return err
		}
	}
	if search != "" {
		find.Filters = []string{search}
	}
	return nil
}

// MemoSearchFilter translates literal browser and MCP search terms into CEL.
func MemoSearchFilter(search *apipb.MemoSearch) (string, error) {
	if search == nil {
		return "", nil
	}
	// Bound allocations before quoting or expanding repeated tag paths.
	if proto.Size(search) > utf8.UTFMax*filter.MaxExpressionSize {
		return "", errLongMemoFilter
	}
	var terms []string
	var start time.Time
	if search.StartDate != "" {
		var err error
		start, err = time.ParseInLocation(time.DateOnly, search.StartDate, store.ShanghaiLocation())
		if err != nil {
			return "", errors.New("startDate must be a valid YYYY-MM-DD date")
		}
		terms = append(terms, "created_ts >= timestamp("+strconv.FormatInt(start.Unix(), 10)+")")
	}
	if search.EndDate != "" {
		end, err := time.ParseInLocation(time.DateOnly, search.EndDate, store.ShanghaiLocation())
		if err != nil {
			return "", errors.New("endDate must be a valid YYYY-MM-DD date")
		}
		if search.StartDate != "" && end.Before(start) {
			return "", errors.New("endDate must be on or after startDate")
		}
		terms = append(terms, "created_ts < timestamp("+strconv.FormatInt(end.AddDate(0, 0, 1).Unix(), 10)+")")
	}
	for _, keyword := range search.Keywords {
		if keyword == "" {
			return "", errors.New("keyword must not be empty")
		}
		terms = append(terms, "content.contains("+strconv.Quote(keyword)+")")
	}
	for _, group := range []struct {
		paths  []string
		op     string
		prefix string
	}{
		{search.AllTags, " && ", ""},
		{search.IncludeAny, " || ", ""},
		{search.ExcludeAny, " || ", "!"},
	} {
		if len(group.paths) == 0 {
			continue
		}
		paths := make([]string, len(group.paths))
		for i, tag := range group.paths {
			if tag == "" {
				return "", errors.New("tag must contain a tag path")
			}
			paths[i] = filter.TagBranchExpression(tag)
		}
		terms = append(terms, group.prefix+"("+strings.Join(paths, group.op)+")")
	}
	if search.HasTags != nil {
		if *search.HasTags {
			terms = append(terms, "size(tags) > 0")
		} else {
			terms = append(terms, "size(tags) == 0")
		}
	}
	flag := func(name string, value *bool) {
		if value != nil {
			terms = append(terms, name+" == "+strconv.FormatBool(*value))
		}
	}
	flag("pinned", search.Pinned)
	flag("has_attachments", search.HasAttachments)
	flag("has_image", search.HasImage)
	flag("has_link", search.HasLink)
	flag("has_code", search.HasCode)
	flag("has_task_list", search.HasTaskList)
	flag("has_incomplete_tasks", search.HasIncompleteTasks)
	if search.CreationChannel != "" {
		if !store.IsMemoCreationChannel(search.CreationChannel) {
			return "", errors.New("creationChannel must be web, telegram, browser_extension, wechat, or unknown")
		}
		terms = append(terms, "creation_channel == "+strconv.Quote(search.CreationChannel))
	}
	expression := strings.Join(terms, " && ")
	if utf8.RuneCountInString(expression) > filter.MaxExpressionSize {
		return "", errLongMemoFilter
	}
	return expression, nil
}
