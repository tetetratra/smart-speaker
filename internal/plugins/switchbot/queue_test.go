package switchbot

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

type sceneTransport func(*http.Request) (*http.Response, error)

func (f sceneTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func sceneResponse(status int, body string) *http.Response {
	return &http.Response{StatusCode: status, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body))}
}

// 仮想時計で実際の送信経路を通し、並行呼び出しの順序と間隔を確認する。
func TestSceneQueueFIFO(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		client := NewSwitchbotClient("token", "secret")
		var paths []string
		var starts []time.Time
		client.http.Transport = sceneTransport(func(r *http.Request) (*http.Response, error) {
			paths = append(paths, r.URL.Path)
			starts = append(starts, time.Now())
			wantSign, err := client.signPayload(r.Header.Get("t"), r.Header.Get("nonce"))
			if err != nil || r.Header.Get("sign") != wantSign || r.Header.Get("Authorization") != "token" {
				t.Error("認証ヘッダーが正しくありません")
			}
			stamp, _ := strconv.ParseInt(r.Header.Get("t"), 10, 64)
			if time.Since(time.UnixMilli(stamp)) > time.Millisecond {
				t.Error("待機後の時刻で署名されていません")
			}
			// 最初の応答を遅くし、送信の重なりも検出する。
			if len(paths) == 1 {
				time.Sleep(1500 * time.Millisecond)
			}
			return sceneResponse(200, `{"statusCode":100,"body":{}}`), nil
		})
		results := make(chan error, 4)
		for i := 0; i < 4; i++ {
			go func() { _, err := client.ExecuteScene(context.Background(), fmt.Sprint(i)); results <- err }()
			synctest.Wait()
		}
		for i := 0; i < 4; i++ {
			if err := <-results; err != nil {
				t.Fatal(err)
			}
		}
		want := []string{"/v1.1/scenes/0/execute", "/v1.1/scenes/1/execute", "/v1.1/scenes/2/execute", "/v1.1/scenes/3/execute"}
		if !reflect.DeepEqual(paths, want) {
			t.Fatalf("送信順 = %v", paths)
		}
		for i := 1; i < len(starts); i++ {
			if starts[i].Sub(starts[i-1]) < time.Second {
				t.Fatalf("送信間隔 = %v", starts[i].Sub(starts[i-1]))
			}
		}
		if starts[1].Sub(starts[0]) != 1500*time.Millisecond {
			t.Fatal("前の応答を待たずに送信しました")
		}
	})
}

func TestSceneQueueCancellationAndFailure(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		client := NewSwitchbotClient("token", "secret")
		var paths []string
		client.http.Transport = sceneTransport(func(r *http.Request) (*http.Response, error) {
			paths = append(paths, r.URL.Path)
			if len(paths) == 1 {
				return sceneResponse(200, `{"statusCode":190,"message":"System error"}`), nil
			}
			return sceneResponse(200, `{"statusCode":100,"body":{}}`), nil
		})
		if _, err := client.ExecuteScene(context.Background(), "failure"); err == nil {
			t.Fatal("失敗が返されません")
		}
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan error, 1)
		go func() { _, err := client.ExecuteScene(ctx, "cancelled"); done <- err }()
		synctest.Wait()
		// 1秒の間隔待ちでキャンセルし、後続が継続できることを確認する。
		cancel()
		if err := <-done; !errors.Is(err, context.Canceled) {
			t.Fatalf("キャンセル結果 = %v", err)
		}
		ctx2, cancel2 := context.WithCancel(context.Background())
		cancel2()
		if _, err := client.ExecuteScene(ctx2, "already-cancelled"); !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
		if _, err := client.ExecuteScene(context.Background(), "success"); err != nil {
			t.Fatal(err)
		}
		want := []string{"/v1.1/scenes/failure/execute", "/v1.1/scenes/success/execute"}
		if !reflect.DeepEqual(paths, want) {
			t.Fatalf("送信 = %v", paths)
		}
	})
}

func TestSceneQueueAuthRetryAndReads(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		client := NewSwitchbotClient("token", "secret")
		var starts []time.Time
		client.http.Transport = sceneTransport(func(r *http.Request) (*http.Response, error) {
			if r.Method == http.MethodGet {
				return sceneResponse(200, `{"statusCode":100,"body":[]}`), nil
			}
			starts = append(starts, time.Now())
			if len(starts) == 1 {
				resp := sceneResponse(401, `{"message":"Unauthorized"}`)
				resp.Header.Set("Date", time.Now().UTC().Format(http.TimeFormat))
				return resp, nil
			}
			return sceneResponse(200, `{"statusCode":100,"body":{}}`), nil
		})
		done := make(chan error, 1)
		go func() { _, err := client.ExecuteScene(context.Background(), "retry"); done <- err }()
		synctest.Wait()
		before := time.Now()
		if _, err := client.ListScenes(context.Background()); err != nil {
			t.Fatal(err)
		}
		if !time.Now().Equal(before) {
			t.Fatal("一覧取得がキュー待ちしました")
		}
		if err := <-done; err != nil {
			t.Fatal(err)
		}
		// 空になったキューへ再投入しても、直前の送信との間隔を守る。
		if _, err := client.ExecuteScene(context.Background(), "next"); err != nil {
			t.Fatal(err)
		}
		if len(starts) != 3 {
			t.Fatalf("送信回数 = %d", len(starts))
		}
		for i := 1; i < len(starts); i++ {
			if starts[i].Sub(starts[i-1]) != time.Second {
				t.Fatalf("送信間隔 = %v", starts[i].Sub(starts[i-1]))
			}
		}
	})
}

// 利用者向け HTTP API と会話用ツールが同じキューを通ることを確認する。
func TestSceneQueueSharedByHTTPAndTool(t *testing.T) {
	var starts []time.Time
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		starts = append(starts, time.Now())
		_, _ = io.WriteString(w, `{"statusCode":100,"body":{}}`)
	}))
	defer server.Close()
	client := newTestClient(server)
	tool := NewScene(client, []Scene{{SceneID: "tool", SceneName: "照明"}})
	mux := http.NewServeMux()
	registerSwitchBotSceneAPI(mux, client, nil, nil)
	first := httptest.NewRecorder()
	mux.ServeHTTP(first, httptest.NewRequest(http.MethodPost, "/api/switchbot/scenes/http/execute", nil))
	if first.Code != http.StatusOK {
		t.Fatalf("HTTP結果 = %d: %s", first.Code, first.Body.String())
	}
	if _, err := tool.Run(context.Background(), map[string]any{"scene_name": "照明"}); err != nil {
		t.Fatal(err)
	}
	if len(starts) != 2 || starts[1].Sub(starts[0]) < 990*time.Millisecond {
		t.Fatalf("送信時刻 = %v", starts)
	}
}

func TestSceneQueueSkipsExpiredWaitingJob(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		client := NewSwitchbotClient("token", "secret")
		var paths []string
		client.http.Transport = sceneTransport(func(r *http.Request) (*http.Response, error) {
			paths = append(paths, r.URL.Path)
			if len(paths) == 1 {
				time.Sleep(2 * time.Second)
				return nil, errors.New("通信失敗")
			}
			return sceneResponse(200, `{"statusCode":100,"body":{}}`), nil
		})
		first := make(chan error, 1)
		go func() { _, err := client.ExecuteScene(context.Background(), "slow"); first <- err }()
		synctest.Wait()
		ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
		defer cancel()
		if _, err := client.ExecuteScene(ctx, "expired"); !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("期限切れ結果 = %v", err)
		}
		if _, err := client.ExecuteScene(context.Background(), "after"); err != nil {
			t.Fatal(err)
		}
		if err := <-first; err == nil {
			t.Fatal("通信失敗が返されません")
		}
		want := []string{"/v1.1/scenes/slow/execute", "/v1.1/scenes/after/execute"}
		if !reflect.DeepEqual(paths, want) {
			t.Fatalf("送信 = %v", paths)
		}
	})
}
