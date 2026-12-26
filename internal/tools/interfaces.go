package tools

import (
	"context"
)

// Handler はNDJSON tool itemから呼び出されるツールの実体です。
type Handler interface {
	Name() string
	Run(ctx context.Context, args map[string]any) (map[string]any, error)
}

// DefinitionProvider はLLM向けのツール定義とアプリ内のメタデータを提供します。
// 任意の tags ([]string) はアクションの一覧・詳細に公開し、LLM向けの定義には含めません。
type DefinitionProvider interface {
	Definition() map[string]any
}

// TitleProvider は完成したツール見出しに添える、任意の件名を提供します。
type TitleProvider interface {
	Title(args map[string]any) string
}
