package tools

import (
	"context"
)

// Handler はNDJSON tool itemから呼び出されるツールの実体です。
type Handler interface {
	Name() string
	Run(ctx context.Context, args map[string]any) (map[string]any, error)
}

// PastHistoryPolicy は、組み込み定義が実行結果を次の会話に残すか指定する。ツールの引数や出力は参照しない。
type PastHistoryPolicy interface {
	OmitFromPastHistory() bool
}

// DefinitionProvider はLLM prompt向けのtool定義を提供します。
type DefinitionProvider interface {
	Definition() map[string]any
}

// TitleProvider は画面の履歴に添える任意のタイトルを提供します。
type TitleProvider interface {
	Title(args map[string]any) string
}
