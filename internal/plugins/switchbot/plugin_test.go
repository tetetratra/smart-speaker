package switchbot

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/tetetratra/smart-speaker/internal/plugin"
	"github.com/tetetratra/smart-speaker/internal/types"
	"gopkg.in/yaml.v3"
)

func toolNames(p *Plugin) []string {
	var names []string
	for _, t := range p.Tools() {
		names = append(names, t.Name())
	}
	return names
}

// トークンとシークレットがなければツールも指示文も出さず、旧リモコンの API を公開しない。
func TestPluginWithoutCredentials(t *testing.T) {
	t.Setenv("SWITCHBOT_TOKEN", "")
	t.Setenv("SWITCHBOT_SECRET", "")
	p, err := New(plugin.Deps{})
	if err != nil {
		t.Fatal(err)
	}
	if names := toolNames(p); len(names) != 0 {
		t.Fatalf("ツールが出ています: %v", names)
	}
	if p.Instructions() != "" {
		t.Fatalf("指示文が出ています: %q", p.Instructions())
	}
	mux := http.NewServeMux()
	p.RegisterHTTP(mux)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/switchbot/scenes", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d、期待値 = %d", rec.Code, http.StatusNotFound)
	}
}

// シーンの一覧を取得できたかにかかわらず、認証設定があればツールを使える。
func TestPluginTools(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("起動時にリクエストしています: %s", r.URL.Path)
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer server.Close()
	p := newPlugin(plugin.Deps{}, newTestClient(server), "")
	if got := strings.Join(toolNames(p), ","); got != "switchbot_execute_scene,switchbot_list_scenes" {
		t.Fatalf("ツール = %s", got)
	}
	if p.Instructions() != "" {
		t.Fatalf("下位のシーンツールのAI向け指示文が残っています: %q", p.Instructions())
	}
	for _, tool := range p.Tools() {
		private, ok := tool.(interface{ AICallable() bool })
		if !ok || private.AICallable() {
			t.Fatal("下位ツールをAIに公開しています", tool.Name())
		}
	}
	mux := http.NewServeMux()
	p.RegisterHTTP(mux)
	for _, req := range []*http.Request{
		httptest.NewRequest(http.MethodGet, "/api/switchbot/scenes", nil),
		httptest.NewRequest(http.MethodPost, "/api/switchbot/scenes/scene-1/execute", nil),
	} {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		if rec.Code != http.StatusNotFound {
			t.Fatalf("旧リモコンAPIが残っています: status = %d", rec.Code)
		}
	}
}

// シーンがなくても、監視が有効ならセンサーの値の読み方をモデルへ伝える。
func TestPluginSensorInstructionsWithoutScenes(t *testing.T) {
	p := &Plugin{watching: true}
	if len(p.Tools()) != 0 {
		t.Fatal("シーンがないのに操作ツールが出ています")
	}
	if p.Instructions() != sensorInstructions {
		t.Fatalf("センサー監視だけの指示文 = %q", p.Instructions())
	}
}

// 未知のキーを黙って無視せず、webhook_url はパスを含む URL だけを受け付ける。
func TestPluginRejectsUnknownConfig(t *testing.T) {
	t.Setenv("SWITCHBOT_TOKEN", "")
	for _, tt := range []struct {
		yaml    string
		wantErr bool
	}{
		{yaml: "{}"},
		{yaml: "device_map: {hub2: id}", wantErr: true},
		{yaml: "unknown: true", wantErr: true},
		{yaml: "webhook_url: https://speaker.example.ts.net:8443/switchbot/webhook/secret"},
		{yaml: "webhook_url: https://speaker.example.ts.net:8443", wantErr: true},
		{yaml: "webhook_url: /switchbot/webhook", wantErr: true},
	} {
		deps := plugin.Deps{Config: func(name string, v any) error {
			if name != "switchbot" {
				t.Fatalf("設定の名前 = %q", name)
			}
			decoder := yaml.NewDecoder(strings.NewReader(tt.yaml))
			decoder.KnownFields(true)
			return decoder.Decode(v)
		}}
		if _, err := New(deps); (err != nil) != tt.wantErr {
			t.Errorf("設定 %q: err = %v", tt.yaml, err)
		}
	}
}

// Hub 2 の自動検出結果に応じて監視と購読元を公開し、シーンは監視と独立して使える。
func TestPluginWatchesHub2(t *testing.T) {
	for _, tt := range []struct {
		name      string
		devices   []Device
		fail      bool
		noDeliver bool
		wantID    string
	}{
		{name: "Hub 2", devices: []Device{{DeviceID: "hub-device", DeviceType: "Hub 2"}}, wantID: "hub-device"},
		{name: "複数なら最初", devices: []Device{{DeviceID: "meter", DeviceType: "Meter"}, {DeviceID: "first", DeviceName: "居間", DeviceType: "Hub 2"}, {DeviceID: "second", DeviceType: "Hub 2"}}, wantID: "first"},
		{name: "対象なし", devices: []Device{{DeviceID: "motion", DeviceType: "Motion Sensor"}}},
		{name: "一覧取得失敗", fail: true},
		{name: "届け先なし", devices: []Device{{DeviceID: "hub-device", DeviceType: "Hub 2"}}, noDeliver: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/v1.1/scenes":
					t.Error("起動時にシーン一覧取得を行っています")
					w.WriteHeader(http.StatusInternalServerError)
				case "/v1.1/devices":
					if tt.noDeliver {
						t.Error("届け先なしでデバイス一覧を取得しています")
					}
					if tt.fail {
						w.WriteHeader(http.StatusInternalServerError)
						_, _ = w.Write([]byte(`{"statusCode":190,"message":"error"}`))
						return
					}
					_ = json.NewEncoder(w).Encode(map[string]any{"statusCode": 100, "body": map[string]any{"deviceList": tt.devices}})
				default:
					if tt.wantID == "" || r.URL.Path != "/v1.1/devices/"+tt.wantID+"/status" {
						t.Errorf("想定外のリクエスト: %s", r.URL.Path)
					}
					_, _ = w.Write([]byte(`{"statusCode":100,"body":{"temperature":25,"humidity":45,"lightLevel":4}}`))
				}
			}))
			defer server.Close()
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			records := make(chan types.ConversationInput, 3)
			deps := plugin.Deps{AppContext: ctx}
			if !tt.noDeliver {
				deps.Deliver = func(_ context.Context, input types.ConversationInput) error {
					records <- input
					return nil
				}
			}
			p := newPlugin(deps, newTestClient(server), "")
			if got := strings.Contains(p.Instructions(), sensorInstructions); got != (tt.wantID != "") {
				t.Fatalf("センサーの指示文の有無 = %v、監視対象 = %q", got, tt.wantID)
			}
			if got := strings.Join(toolNames(p), ","); got != "switchbot_execute_scene,switchbot_list_scenes" {
				t.Fatalf("監視の有無にかかわらずシーンを使えるはずです: %s", got)
			}
			sources := p.SubscribableSources()
			if tt.wantID == "" {
				if len(sources) != 0 {
					t.Fatalf("監視しないのに Sources = %#v", sources)
				}
				return
			}
			if len(sources) != 3 || sources[TemperatureSource] == "" || sources[HumiditySource] == "" || sources[LightSource] == "" {
				t.Fatalf("Sources = %#v", sources)
			}
			for range 3 {
				select {
				case input := <-records:
					if !input.Subscribable {
						t.Fatal("購読できない記録です")
					}
				case <-time.After(time.Second):
					t.Fatal("起動直後の計測値が届きません")
				}
			}
		})
	}
}
