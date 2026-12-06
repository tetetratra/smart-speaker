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
)

// 人感センサーが人を検知した通知だけを、センサーの名前つきで記録にし、それ以外の通知は 200 を返して捨てる。
func TestMotionWebhookHandler(t *testing.T) {
	now := time.Date(2026, 12, 7, 9, 0, 0, 0, time.UTC)
	names := map[string]string{"B0E9FEBDC4EE": "玄関"}
	for _, tt := range []struct {
		name       string
		method     string
		body       string
		wantStatus int
		wantRecord bool
		wantTitle  string
		wantText   string
		wantName   string
	}{
		{name: "検知", method: http.MethodPost, body: `{"eventType":"changeReport","eventVersion":"1","context":{"deviceType":"WoPresence","deviceMac":"B0E9FEBDC4EE","detectionState":"DETECTED","battery":100,"timeOfSample":1}}`, wantStatus: http.StatusOK, wantRecord: true, wantTitle: "人を検知（玄関）", wantText: "人感センサー「玄関」が人を検知しました。", wantName: "玄関"},
		{name: "表にない機器の検知", method: http.MethodPost, body: `{"context":{"deviceType":"WoPresence","deviceMac":"UNKNOWN","detectionState":"DETECTED"}}`, wantStatus: http.StatusOK, wantRecord: true, wantTitle: "人を検知", wantText: "人感センサーが人を検知しました。"},
		{name: "検知なし", method: http.MethodPost, body: `{"context":{"deviceType":"WoPresence","detectionState":"NOT_DETECTED"}}`, wantStatus: http.StatusOK},
		{name: "Hub 2", method: http.MethodPost, body: `{"context":{"deviceType":"WoHub2","temperature":20}}`, wantStatus: http.StatusOK},
		{name: "JSONでない", method: http.MethodPost, body: `x`, wantStatus: http.StatusBadRequest},
		{name: "GET", method: http.MethodGet, wantStatus: http.StatusMethodNotAllowed},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var got []types.ConversationInput
			handler := motionWebhookHandler(func(_ context.Context, input types.ConversationInput) error {
				got = append(got, input)
				return nil
			}, names, func() time.Time { return now })
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, httptest.NewRequest(tt.method, "/hook", strings.NewReader(tt.body)))
			if rec.Code != tt.wantStatus {
				t.Fatalf("status = %d、期待値 = %d", rec.Code, tt.wantStatus)
			}
			if !tt.wantRecord {
				if len(got) != 0 {
					t.Fatalf("記録が届いています: %#v", got)
				}
				return
			}
			if len(got) != 1 {
				t.Fatalf("記録の数 = %d", len(got))
			}
			r := got[0]
			if !r.Subscribable || r.ModelShouldRespond || r.Record.Source != MotionSource || !r.Record.External || r.Record.Role != types.RoleSystem || !r.Record.CreatedAt.Equal(now) {
				t.Fatalf("記録 = %#v", r)
			}
			if r.Record.Title != tt.wantTitle || r.Record.Text != tt.wantText {
				t.Fatalf("Title = %q、Text = %q", r.Record.Title, r.Record.Text)
			}
			if got, _ := r.Record.Metadata["device_name"].(string); got != tt.wantName {
				t.Fatalf("device_name = %q、Metadata = %#v", got, r.Record.Metadata)
			}
		})
	}
}

// 人感センサーがあり webhook_url があれば、送信先が未登録なら登録し（照会に失敗しても試す）、URL のパスで受ける。
func TestPluginMotionWebhook(t *testing.T) {
	const webhookURL = "https://speaker.example.ts.net:8443/switchbot/webhook/secret"
	for _, tt := range []struct {
		name       string
		devices    []Device
		webhookURL string
		registered []string
		wantSetup  bool
		wantWatch  bool
	}{
		// 実機では、送信先が1件もないと照会が statusCode 190 で失敗する。
		{name: "未登録（照会が失敗）なら登録", devices: []Device{{DeviceID: "m", DeviceName: "玄関", DeviceType: "Motion Sensor"}}, webhookURL: webhookURL, wantSetup: true, wantWatch: true},
		{name: "別の送信先だけなら登録", devices: []Device{{DeviceID: "m", DeviceName: "玄関", DeviceType: "Motion Sensor"}}, webhookURL: webhookURL, registered: []string{"https://other.example/hook"}, wantSetup: true, wantWatch: true},
		{name: "登録済みなら何もしない", devices: []Device{{DeviceID: "m", DeviceName: "玄関", DeviceType: "Motion Sensor"}}, webhookURL: webhookURL, registered: []string{webhookURL}, wantWatch: true},
		{name: "人感センサーなし", devices: []Device{{DeviceID: "x", DeviceType: "Meter"}}, webhookURL: webhookURL},
		{name: "URLなし", devices: []Device{{DeviceID: "m", DeviceName: "玄関", DeviceType: "Motion Sensor"}}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var setupURL string
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/v1.1/scenes":
					_ = json.NewEncoder(w).Encode(map[string]any{"statusCode": 100, "body": []any{}})
				case "/v1.1/devices":
					_ = json.NewEncoder(w).Encode(map[string]any{"statusCode": 100, "body": map[string]any{"deviceList": tt.devices}})
				case "/v1.1/webhook/queryWebhook":
					if !tt.wantWatch {
						t.Error("監視しないのに送信先を照会しています")
					}
					if tt.registered == nil {
						_, _ = w.Write([]byte(`{"statusCode":190,"body":{},"message":""}`))
						return
					}
					_ = json.NewEncoder(w).Encode(map[string]any{"statusCode": 100, "body": map[string]any{"urls": tt.registered}})
				case "/v1.1/webhook/setupWebhook":
					var body map[string]string
					_ = json.NewDecoder(r.Body).Decode(&body)
					if body["action"] != "setupWebhook" || body["deviceList"] != "ALL" || r.Header.Get("sign") == "" {
						t.Errorf("登録のリクエスト = %#v", body)
					}
					setupURL = body["url"]
					_ = json.NewEncoder(w).Encode(map[string]any{"statusCode": 100, "body": map[string]any{}})
				default:
					t.Errorf("想定外のリクエスト: %s", r.URL.Path)
				}
			}))
			defer server.Close()
			records := make(chan types.ConversationInput, 1)
			deps := plugin.Deps{AppContext: context.Background(), Deliver: func(_ context.Context, input types.ConversationInput) error {
				records <- input
				return nil
			}}
			p := newPlugin(deps, newTestClient(server), tt.webhookURL)
			if (setupURL != "") != tt.wantSetup || (tt.wantSetup && setupURL != webhookURL) {
				t.Fatalf("登録した送信先 = %q", setupURL)
			}
			if got := p.SubscribableSources()[MotionSource] != ""; got != tt.wantWatch {
				t.Fatalf("購読元の有無 = %v", got)
			}
			if got := strings.Contains(p.Instructions(), motionInstructions); got != tt.wantWatch {
				t.Fatalf("指示文の有無 = %v", got)
			}
			mux := http.NewServeMux()
			p.RegisterHTTP(mux)
			rec := httptest.NewRecorder()
			mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/switchbot/webhook/secret", strings.NewReader(`{"context":{"deviceType":"WoPresence","deviceMac":"m","detectionState":"DETECTED"}}`)))
			if !tt.wantWatch {
				if rec.Code != http.StatusNotFound {
					t.Fatalf("監視しないのに受け口があります: status = %d", rec.Code)
				}
				return
			}
			if rec.Code != http.StatusOK || len(records) != 1 {
				t.Fatalf("status = %d、記録の数 = %d", rec.Code, len(records))
			}
			// 起動時の一覧から作った表で、センサーの名前を引ける。
			if input := <-records; input.Record.Metadata["device_name"] != "玄関" {
				t.Fatalf("記録 = %#v", input.Record)
			}
		})
	}
}
