package switchbot

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
)

func TestSceneToolDefinition(t *testing.T) {
	def := NewScene(&Client{}).Definition()
	if def["name"] != sceneToolName {
		t.Fatalf("name = %#v", def["name"])
	}
	if !strings.Contains(def["description"].(string), sceneListToolName) {
		t.Fatalf("最新のシーン名の確認方法がありません: %#v", def)
	}
	params := def["parameters"].(map[string]any)
	property := params["properties"].(map[string]any)["scene_name"].(map[string]any)
	if property["type"] != "string" || property["enum"] != nil {
		t.Fatalf("scene_name は列挙せず文字列で受ける必要があります: %#v", property)
	}
	if !reflect.DeepEqual(params["required"], []string{"scene_name"}) {
		t.Fatalf("required = %#v", params["required"])
	}
}

func TestSceneListTool(t *testing.T) {
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/v1.1/scenes" {
			t.Errorf("request = %s %s", r.Method, r.URL.Path)
			return
		}
		requests++
		var scenes []map[string]string
		switch requests {
		case 1:
			scenes = []map[string]string{{"sceneId": "scene-1", "sceneName": "換気扇をつける"}}
		case 2:
			scenes = []map[string]string{{"sceneId": "scene-2", "sceneName": "照明"}}
		default:
			scenes = []map[string]string{}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"statusCode": 100, "body": scenes})
	}))
	defer server.Close()
	tool := &SceneListTool{client: newTestClient(server)}
	if tool.Definition()["name"] != sceneListToolName {
		t.Fatalf("definition = %#v", tool.Definition())
	}
	for _, want := range []string{
		`{"scenes":[{"id":"scene-1","name":"換気扇をつける"}]}`,
		`{"scenes":[{"id":"scene-2","name":"照明"}]}`,
		`{"scenes":[]}`,
	} {
		got, err := tool.Run(context.Background(), nil)
		if err != nil {
			t.Fatal(err)
		}
		raw, err := json.Marshal(got)
		if err != nil || string(raw) != want {
			t.Fatalf("一覧 = %s %v、期待値 = %s", raw, err, want)
		}
	}
	if _, err := tool.Run(context.Background(), map[string]any{"unknown": true}); err == nil {
		t.Fatal("不正な引数を受け付けました")
	}
}

func TestSceneToolRunUsesCurrentSceneName(t *testing.T) {
	var paths []string
	listCount := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.Method+" "+r.URL.Path)
		if r.Method == http.MethodGet && r.URL.Path == "/v1.1/scenes" {
			listCount++
			id := "scene-1"
			name := "換気扇をつける"
			if listCount > 1 {
				id, name = "scene-2", "換気扇を消す"
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"statusCode": 100, "body": []map[string]string{{"sceneId": id, "sceneName": name}}})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"statusCode": 100, "body": map[string]any{}})
	}))
	defer server.Close()
	tool := NewScene(newTestClient(server))

	// 取得が成功した一覧にない名前では実行せず、次の呼び出しでは新しい一覧を使う。
	if _, err := tool.Run(context.Background(), map[string]any{"scene_name": "換気扇を消す"}); err == nil {
		t.Fatal("まだないシーンを実行しました")
	}
	result, err := tool.Run(context.Background(), map[string]any{"scene_name": "換気扇を消す"})
	if err != nil || result["scene_id"] != "scene-2" {
		t.Fatalf("Run() = %#v, %v", result, err)
	}
	if !reflect.DeepEqual(paths, []string{"GET /v1.1/scenes", "GET /v1.1/scenes", "POST /v1.1/scenes/scene-2/execute"}) {
		t.Fatalf("リクエスト = %v", paths)
	}
}

func TestSceneToolRejectsUnknownOrAmbiguousName(t *testing.T) {
	for _, tt := range []struct{ name, request, body string }{
		{"未知", "エアコン", `[{"sceneId":"off","sceneName":"【エアコン】オフ"}]`},
		{"同名", "照明", `[{"sceneId":"on","sceneName":"照明"},{"sceneId":"off","sceneName":"照明"}]`},
		{"欠損", "照明", `null`},
	} {
		t.Run(tt.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || r.URL.Path != "/v1.1/scenes" {
					t.Errorf("誤ったシーン操作が送信されました: %s %s", r.Method, r.URL.Path)
				}
				_, _ = w.Write([]byte(`{"statusCode":100,"body":` + tt.body + `}`))
			}))
			defer server.Close()
			_, err := NewScene(newTestClient(server)).Run(context.Background(), map[string]any{"scene_name": tt.request})
			if err == nil || !strings.Contains(err.Error(), "外部操作は実行していません") {
				t.Fatalf("引数エラーに未実行の説明がありません: %v", err)
			}
		})
	}
}

func TestSceneToolRunRequiresSceneName(t *testing.T) {
	tool := NewScene(&Client{})
	for _, args := range []map[string]any{{}, {"scene_name": 123}, {"scene_name": " "}} {
		if _, err := tool.Run(context.Background(), args); err == nil {
			t.Fatalf("不正なシーン名を受け付けました: %#v", args)
		}
	}
}
