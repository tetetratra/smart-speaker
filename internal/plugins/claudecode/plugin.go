// Package claudecode は、手元の Mac で動く Claude Code と Codex を会話から使うプラグイン。
//
// 依頼・承認の回答・取り消し・一覧・読み出しの AI ツールと、Mac の agent-bridge（services/agent-bridge）から
// 承認依頼・完了・失敗の通知を受け取る HTTP（/api/agent-events）を持つ。通知は会話へ届ける（Deps.Deliver）。
// agent-bridge とのやりとりは agentbridge にある。
//
// 共有トークンは環境変数 AGENT_BRIDGE_TOKEN で渡す。URL は plugins.claudecode.url と plugins.codex.url に書く。
package claudecode

import (
	"log"
	"net/http"
	"os"
	"strings"

	"github.com/tetetratra/smart-speaker/internal/plugin"
	"github.com/tetetratra/smart-speaker/internal/plugins/claudecode/agentbridge"
	"github.com/tetetratra/smart-speaker/internal/tools"
)

const name = "claudecode"

// Config は config.yaml の plugins.claudecode と plugins.codex。
type Config struct {
	// URL は手元の Mac で動く agent-bridge の URL。
	URL string `yaml:"url"`
}

// Plugin は共通の通知受付を持ち、Claude Code と Codex の連携を作る。
// URL か共有トークンがないエージェントのツールと指示文は出さない。
type Plugin struct {
	service *agentbridge.Service
	codex   *agentbridge.Service
	token   string
}

// New は両エージェントの連携と、共通の通知受付を作る。
func New(deps plugin.Deps) (*Plugin, error) {
	var cfg Config
	if err := deps.DecodeConfig(name, &cfg); err != nil {
		return nil, err
	}
	var codexCfg Config
	if err := deps.DecodeConfig("codex", &codexCfg); err != nil {
		return nil, err
	}
	token := strings.TrimSpace(os.Getenv("AGENT_BRIDGE_TOKEN"))
	p := &Plugin{token: token}
	for _, entry := range []struct {
		agent  agentbridge.Agent
		url    string
		target **agentbridge.Service
	}{
		{agentbridge.Claude, cfg.URL, &p.service},
		{agentbridge.Codex, codexCfg.URL, &p.codex},
	} {
		url := strings.TrimRight(strings.TrimSpace(entry.url), "/")
		if url == "" || token == "" {
			log.Printf("agent-bridge: %s のURLか AGENT_BRIDGE_TOKEN が未設定のため、連携を無効にします", entry.agent.Label())
			continue
		}
		if entry.agent == agentbridge.Codex {
			url += "/codex"
		}
		*entry.target = agentbridge.NewService(agentbridge.NewClient(url, token, entry.agent), deps.Deliver)
	}
	return p, nil
}

func (p *Plugin) Name() string { return name }

func (p *Plugin) Tools() []tools.Handler { return agentTools(p.service) }

func agentTools(service *agentbridge.Service) []tools.Handler {
	if service == nil {
		return nil
	}
	handlers := make([]tools.Handler, 0, len(Operations))
	for _, operation := range Operations {
		handlers = append(handlers, &Tool{Service: service, Operation: operation})
	}
	return handlers
}

// RegisterHTTP は通知の受け口を登録する。無効なときは 503 を返す。
func (p *Plugin) RegisterHTTP(mux *http.ServeMux) {
	registerAgentEventsAPI(mux, p.service, p.token, p.codex)
}

func (p *Plugin) Instructions() string {
	if p.service == nil {
		return ""
	}
	return instructions
}

// Codex は共通の通知受付を二重登録せず、Codex のツールと利用方針だけを公開する。
func (p *Plugin) Codex() *CodexPlugin { return &CodexPlugin{service: p.codex} }

type CodexPlugin struct{ service *agentbridge.Service }

func (p *CodexPlugin) Name() string           { return "codex" }
func (p *CodexPlugin) Tools() []tools.Handler { return agentTools(p.service) }
func (p *CodexPlugin) Instructions() string {
	if p.service == nil {
		return ""
	}
	return agentbridge.Codex.Text(instructions)
}
