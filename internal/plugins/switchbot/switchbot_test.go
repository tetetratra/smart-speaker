package switchbot

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"
)

func newTestClient(server *httptest.Server) *Client {
	client := NewSwitchbotClient("token", "secret")
	client.baseURL = server.URL
	client.http = server.Client()
	return client
}

func TestClientListScenes(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/v1.1/scenes" {
			t.Fatalf("request = %s %s", r.Method, r.URL.Path)
		}
		if r.Header.Get("Authorization") == "" || r.Header.Get("sign") == "" {
			t.Fatalf("missing auth headers: %#v", r.Header)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"statusCode": 100,
			"message":    "success",
			"body": []map[string]string{
				{"sceneId": "scene-1", "sceneName": "換気扇をつける"},
				{"sceneId": "scene-3", "sceneName": "照明を消す"},
			},
		})
	}))
	defer server.Close()

	scenes, err := newTestClient(server).ListScenes(context.Background())
	if err != nil {
		t.Fatalf("ListScenes() error = %v", err)
	}
	if len(scenes) != 2 {
		t.Fatalf("len(scenes) = %d, want 2: %#v", len(scenes), scenes)
	}
	if scenes[0] != (Scene{SceneID: "scene-1", SceneName: "換気扇をつける"}) {
		t.Fatalf("scenes[0] = %#v", scenes[0])
	}
	if scenes[1] != (Scene{SceneID: "scene-3", SceneName: "照明を消す"}) {
		t.Fatalf("scenes[1] = %#v", scenes[1])
	}
}

// 同期用に、不完全な一覧を成功とみなさない。真正な空配列はSceneListToolで確認する。
func TestClientListScenesRejectsIncompleteList(t *testing.T) {
	for _, body := range []string{
		`{"statusCode":100}`,
		`{"statusCode":100,"body":null}`,
		`{"statusCode":100,"body":[{"sceneId":"","sceneName":"欠損"}]}`,
		`{"statusCode":100,"body":[{"sceneId":"scene","sceneName":""}]}`,
		`{"statusCode":100,"body":[{"sceneId":"scene","sceneName":"照明"},{"sceneId":"scene","sceneName":"換気"}]}`,
	} {
		t.Run(body, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				_, _ = w.Write([]byte(body))
			}))
			defer server.Close()
			if scenes, err := newTestClient(server).ListScenes(context.Background()); err == nil || scenes != nil {
				t.Fatalf("不完全な一覧 = %#v, %v", scenes, err)
			}
		})
	}
}

func TestClientListScenesDecodeError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("{"))
	}))
	defer server.Close()

	if _, err := newTestClient(server).ListScenes(context.Background()); err == nil {
		t.Fatal("expected error, got nil")
	}
}

func TestClientListScenesRejectsUnauthorized(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("switchbot-request-id", "req-scenes-401")
		w.WriteHeader(http.StatusUnauthorized)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"message": "Unauthorized",
		})
	}))
	defer server.Close()

	_, err := newTestClient(server).ListScenes(context.Background())
	if err == nil {
		t.Fatal("expected error, got nil")
	}
	if got := err.Error(); got == "" || !containsAll(got, "http_status=401", "Unauthorized", "req-scenes-401", `diagnostic_category="auth_failed"`) {
		t.Fatalf("unexpected error = %v", err)
	}
}

func TestClientExecuteScene(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/v1.1/scenes/scene-1/execute" {
			t.Fatalf("request = %s %s", r.Method, r.URL.Path)
		}
		if r.Header.Get("Authorization") == "" || r.Header.Get("sign") == "" {
			t.Fatalf("missing auth headers: %#v", r.Header)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"statusCode": 100,
			"message":    "success",
			"body":       map[string]any{},
		})
	}))
	defer server.Close()

	out, err := newTestClient(server).ExecuteScene(context.Background(), "scene-1")
	if err != nil {
		t.Fatalf("ExecuteScene() error = %v", err)
	}
	if out["scene_id"] != "scene-1" {
		t.Fatalf("scene_id = %#v", out["scene_id"])
	}
	if out["http_status"] != http.StatusOK {
		t.Fatalf("http_status = %#v", out["http_status"])
	}
}

func TestClientExecuteSceneRequiresSceneID(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Fatal("server should not be called")
	}))
	defer server.Close()

	if _, err := newTestClient(server).ExecuteScene(context.Background(), " "); err == nil {
		t.Fatal("expected error, got nil")
	}
}

func TestClientExecuteSceneRejectsAPIFailure(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("switchbot-request-id", "req-scene-190")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"statusCode": 190,
			"message":    "System error",
			"body":       map[string]any{},
		})
	}))
	defer server.Close()

	_, err := newTestClient(server).ExecuteScene(context.Background(), "scene-1")
	if err == nil {
		t.Fatal("expected error, got nil")
	}
	if got := err.Error(); got == "" || !containsAll(got, "status_code=190", "System error", "req-scene-190", `diagnostic_category="api_failure"`) {
		t.Fatalf("unexpected error = %v", err)
	}
}

func TestClientGetStatusRejectsUnauthorized(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("switchbot-request-id", "req-status-401")
		w.WriteHeader(http.StatusUnauthorized)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"message": "Unauthorized",
		})
	}))
	defer server.Close()

	_, err := newTestClient(server).GetStatus(context.Background(), "hub-device")
	if err == nil {
		t.Fatal("expected error, got nil")
	}
	if got := err.Error(); got == "" || !containsAll(got, "http_status=401", "Unauthorized", "req-status-401", `diagnostic_category="auth_failed"`) {
		t.Fatalf("unexpected error = %v", err)
	}
}

func TestClientAppliesFreshAuthPerRequest(t *testing.T) {
	var requests []*http.Request
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests = append(requests, r.Clone(context.Background()))
		_ = json.NewEncoder(w).Encode(map[string]any{
			"statusCode": 100,
			"message":    "success",
			"body":       map[string]any{},
		})
	}))
	defer server.Close()

	client := newTestClient(server)
	for i := 0; i < 2; i++ {
		if _, err := client.GetStatus(context.Background(), "device-id"); err != nil {
			t.Fatalf("GetStatus() error = %v", err)
		}
	}

	if len(requests) != 2 {
		t.Fatalf("len(requests) = %d, want 2", len(requests))
	}

	seenNonce := map[string]bool{}
	for i, req := range requests {
		assertValidSwitchBotAuth(t, req)
		nonce := req.Header.Get("nonce")
		if seenNonce[nonce] {
			t.Fatalf("request %d reused nonce %q", i, nonce)
		}
		seenNonce[nonce] = true
	}
}

func TestClientRetriesWithServerDateOnUnauthorized(t *testing.T) {
	attempts := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		attempts++
		timestamp := r.Header.Get("t")
		millis, err := strconv.ParseInt(timestamp, 10, 64)
		if err != nil {
			t.Fatalf("timestamp parse error: %v", err)
		}
		requestTime := time.UnixMilli(millis)
		skew := time.Since(requestTime)
		if skew < -2*time.Minute || skew > 2*time.Minute {
			w.Header().Set("Date", time.Now().UTC().Format(http.TimeFormat))
			w.WriteHeader(http.StatusUnauthorized)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"message": "Unauthorized",
			})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"statusCode": 100,
			"message":    "success",
			"body": []map[string]string{
				{"sceneId": "scene-1", "sceneName": "換気扇をつける"},
			},
		})
	}))
	defer server.Close()

	client := newTestClient(server)
	client.clockSkew.Store((-10 * time.Minute).Nanoseconds())

	scenes, err := client.ListScenes(context.Background())
	if err != nil {
		t.Fatalf("ListScenes() error = %v", err)
	}
	if attempts != 2 {
		t.Fatalf("attempts = %d, want 2", attempts)
	}
	if len(scenes) != 1 || scenes[0].SceneID != "scene-1" {
		t.Fatalf("scenes = %#v", scenes)
	}
	if got := time.Duration(client.clockSkew.Load()); got < -2*time.Minute || got > 2*time.Minute {
		t.Fatalf("clockSkew = %s, want near zero", got)
	}
}

func TestSwitchBotDiagnosticCategory(t *testing.T) {
	tests := []struct {
		name       string
		httpStatus int
		statusCode int
		message    string
		want       string
	}{
		{
			name:       "auth failure",
			httpStatus: http.StatusUnauthorized,
			message:    "Unauthorized",
			want:       "auth_failed",
		},
		{
			name:       "clock skew or signature",
			httpStatus: http.StatusUnauthorized,
			message:    "timestamp is invalid",
			want:       "clock_skew_or_signature",
		},
		{
			name:       "rate limited",
			httpStatus: http.StatusTooManyRequests,
			message:    "Too Many Requests",
			want:       "rate_limited",
		},
		{
			name:       "api failure",
			httpStatus: http.StatusOK,
			statusCode: 190,
			message:    "System error",
			want:       "api_failure",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := switchBotDiagnosticCategory(tt.httpStatus, tt.statusCode, tt.message); got != tt.want {
				t.Fatalf("switchBotDiagnosticCategory() = %q, want %q", got, tt.want)
			}
		})
	}
}

func assertValidSwitchBotAuth(t *testing.T, req *http.Request) {
	t.Helper()

	if got := req.Header.Get("Authorization"); got != "token" {
		t.Fatalf("Authorization = %q, want token", got)
	}

	timestamp := req.Header.Get("t")
	if len(timestamp) != 13 {
		t.Fatalf("t = %q, want 13-digit millisecond timestamp", timestamp)
	}
	if _, err := strconv.ParseInt(timestamp, 10, 64); err != nil {
		t.Fatalf("t = %q, want numeric timestamp: %v", timestamp, err)
	}

	nonce := req.Header.Get("nonce")
	if nonce == "" {
		t.Fatal("nonce is empty")
	}

	mac := hmac.New(sha256.New, []byte("secret"))
	if _, err := mac.Write([]byte("token" + timestamp + nonce)); err != nil {
		t.Fatalf("mac.Write() error = %v", err)
	}
	wantSignature := base64.StdEncoding.EncodeToString(mac.Sum(nil))
	if got := req.Header.Get("sign"); got != wantSignature {
		t.Fatalf("sign = %q, want signature for request timestamp and nonce", got)
	}
}

func containsAll(text string, substrings ...string) bool {
	for _, s := range substrings {
		if !strings.Contains(text, s) {
			return false
		}
	}
	return true
}

// 物理デバイスだけを API の並び順で取得し、赤外線リモコンは含めない。
func TestClientListDevices(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/v1.1/devices" {
			t.Errorf("想定外のリクエスト: %s %s", r.Method, r.URL.Path)
		}
		assertValidSwitchBotAuth(t, r)
		_, _ = w.Write([]byte(`{"statusCode":100,"body":{"deviceList":[{"deviceId":"hub","deviceName":"居間","deviceType":"Hub 2"},{"deviceId":"meter","deviceName":"寝室","deviceType":"Meter"}],"infraredRemoteList":[{"deviceId":"ir","remoteType":"Air Conditioner"}]}}`))
	}))
	defer server.Close()
	got, err := newTestClient(server).ListDevices(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0] != (Device{DeviceID: "hub", DeviceName: "居間", DeviceType: "Hub 2"}) || got[1] != (Device{DeviceID: "meter", DeviceName: "寝室", DeviceType: "Meter"}) {
		t.Fatalf("デバイス一覧 = %#v", got)
	}
}

// ListDevices 自身も API の失敗を呼び出し元へ返す。
func TestClientListDevicesRejectsAPIFailure(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"statusCode":190,"message":"System error"}`))
	}))
	defer server.Close()
	if _, err := newTestClient(server).ListDevices(context.Background()); err == nil {
		t.Fatal("API の失敗が返されません")
	}
}
