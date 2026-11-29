package agentbridge

import "strings"

// Agent はブリッジで実行するエージェント。空文字は既存の Claude Code 連携として扱う。
type Agent string

const (
	Claude Agent = "claude"
	Codex  Agent = "codex"
)

// Text は共通の利用方針やツール説明を、エージェントに合わせる。
// エージェントが返した依頼・結果などのデータには使わない。
func (a Agent) Text(text string) string {
	if a == Codex {
		return strings.NewReplacer("Claude Code", "Codex", "claude_code", "codex").Replace(text)
	}
	return text
}

func (a Agent) Label() string  { return a.Text("Claude Code") }
func (a Agent) Source() string { return a.Text("claude_code") }
