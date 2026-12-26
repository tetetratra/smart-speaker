package conversation

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"time"

	"github.com/tetetratra/smart-speaker/internal/states/conversationhistory"
	"github.com/tetetratra/smart-speaker/internal/tools"
	"github.com/tetetratra/smart-speaker/internal/types"
)

const (
	defaultQueryLimit = 10
	maxQueryLimit     = 100
)

// QueryTool は保存された会話履歴を、指定された条件・順序・件数で読み出す。
type QueryTool struct {
	History *conversationhistory.Store
}

type historyQuery struct {
	Where *historyWhere `json:"where"`
	Order string        `json:"order"`
	Limit *int          `json:"limit"`
}
type historyWhere struct {
	Source    *string `json:"source"`
	Title     *string `json:"title"`
	Role      *string `json:"role"`
	CreatedAt *struct {
		GTE *time.Time `json:"gte"`
		LT  *time.Time `json:"lt"`
	} `json:"created_at"`
}

func (w historyWhere) matches(record types.ConversationInput) bool {
	if w.Source != nil && record.Source != *w.Source ||
		w.Title != nil && record.Title != *w.Title ||
		w.Role != nil && record.Role != *w.Role {
		return false
	}
	if w.CreatedAt != nil {
		if w.CreatedAt.GTE != nil && record.CreatedAt.Before(*w.CreatedAt.GTE) ||
			w.CreatedAt.LT != nil && !record.CreatedAt.Before(*w.CreatedAt.LT) {
			return false
		}
	}
	return true
}

func (t *QueryTool) Name() string { return "query_conversation_history" }

func (t *QueryTool) Run(ctx context.Context, args map[string]any) (map[string]any, error) {
	raw, err := json.Marshal(args)
	if err != nil {
		return nil, err
	}
	var query historyQuery
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&query); err != nil {
		return nil, fmt.Errorf("クエリの形式が不正です: %w", err)
	}
	if query.Where == nil {
		return nil, fmt.Errorf("whereに絞り込み条件を指定してください。条件がない場合は{}を指定してください")
	}
	if query.Order == "" {
		query.Order = "created_at desc"
	}
	if query.Order != "created_at asc" && query.Order != "created_at desc" {
		return nil, fmt.Errorf("orderはcreated_at ascまたはcreated_at descを指定してください")
	}
	limit := defaultQueryLimit
	if query.Limit != nil {
		limit = *query.Limit
	}
	if limit < 1 || limit > maxQueryLimit {
		return nil, fmt.Errorf("limitは1〜%dの整数で指定してください", maxQueryLimit)
	}
	var matches []types.ConversationInput
	if err := t.History.WalkOriginals(func(record types.ConversationInput) bool {
		if ctx.Err() != nil {
			return false
		}
		if query.Where.matches(record) {
			matches = append(matches, record)
		}
		return true
	}); err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	slices.SortStableFunc(matches, func(a, b types.ConversationInput) int {
		cmp := a.CreatedAt.Compare(b.CreatedAt)
		if query.Order == "created_at desc" {
			return -cmp
		}
		return cmp
	})
	if len(matches) > limit {
		matches = matches[:limit]
	}
	records := make([]map[string]any, 0, len(matches))
	for _, record := range matches {
		records = append(records, RecordMessage(record))
	}
	return map[string]any{"records": records}, nil
}

func (t *QueryTool) Definition() map[string]any {
	str := map[string]any{"type": "string"}
	timestamp := map[string]any{"type": "string", "description": "RFC3339の日時"}
	return map[string]any{
		"type": "function", "name": t.Name(),
		"tags":        []string{"会話", "情報"},
		"description": "保存済みの会話履歴（退避済みも含む）を読み取り専用で検索します。where内の条件はすべて満たす記録だけを返します。source・title・roleは完全一致、created_atはgte以上・lt未満です。orderはcreated_atの降順（既定）または昇順、limitは既定10件・最大100件です。結果はrecords配列で、本文は保存されている範囲だけ、画像などは参照情報だけを返します。",
		"parameters": map[string]any{
			"type": "object",
			"properties": map[string]any{
				"where": map[string]any{"type": "object", "properties": map[string]any{
					"source": str, "title": str, "role": str,
					"created_at": map[string]any{"type": "object", "properties": map[string]any{"gte": timestamp, "lt": timestamp}, "additionalProperties": false},
				}, "additionalProperties": false},
				"order": map[string]any{"type": "string", "enum": []string{"created_at desc", "created_at asc"}, "description": "省略時はcreated_at desc"},
				"limit": map[string]any{"type": "integer", "minimum": 1, "maximum": maxQueryLimit, "description": "省略時は10件"},
			},
			"required": []string{"where"}, "additionalProperties": false,
		},
	}
}

var _ tools.Handler = (*QueryTool)(nil)
var _ tools.DefinitionProvider = (*QueryTool)(nil)
