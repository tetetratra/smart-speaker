package mcp

import (
	"context"
	"errors"
	"time"

	"github.com/tetetratra/smart-speaker/internal/tools/javascript"
)

const allowHookTimeout = 100 * time.Millisecond

// allowToolCall はツールに設定があるときだけ実行する。エラーにはスクリプトや引数の内容を含めない。
func (s *server) allowToolCall(ctx context.Context, toolName string, args map[string]any) error {
	if s.hookTargetsMissing.Load() {
		return errors.New("tool_allow_hooks の対象が見つからないため、このMCPサーバーのツールは実行できません")
	}
	source, ok := s.cfg.ToolAllowHooks[toolName]
	if !ok {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, allowHookTimeout)
	defer cancel()
	allowed, err := javascript.RunPredicate(ctx, source, args)
	if err != nil || ctx.Err() != nil {
		return errors.New("tool_allow_hooks の許可条件を評価できなかったため、このMCPツールは実行していません")
	}
	if !allowed {
		return errors.New("tool_allow_hooks の許可条件を満たさないため、このMCPツールは実行していません")
	}
	return nil
}
