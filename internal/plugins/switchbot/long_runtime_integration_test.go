package switchbot

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"net/http"
	"strconv"
	"testing"
	"testing/synctest"
	"time"
)

// #42: 長時間稼働する同一のクライアントで、定期的なセンサー取得と
// AIのシーン実行を繰り返す。外部APIの時刻ずれと署名の検証も模擬する。
func TestLongRunningSwitchBotClientRecoversAuthentication(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		client := NewSwitchbotClient("token", "secret")
		scene := NewScene(client)
		seenNonces := map[string]bool{}
		var offset time.Duration
		var day, rejected, executed, readings int
		client.http.Transport = sceneTransport(func(r *http.Request) (*http.Response, error) {
			stamp, err := strconv.ParseInt(r.Header.Get("t"), 10, 64)
			nonce := r.Header.Get("nonce")
			mac := hmac.New(sha256.New, []byte("secret"))
			_, _ = mac.Write([]byte("token" + r.Header.Get("t") + nonce))
			if err != nil || nonce == "" || seenNonces[nonce] || r.Header.Get("Authorization") != "token" || r.Header.Get("sign") != base64.StdEncoding.EncodeToString(mac.Sum(nil)) {
				t.Error("HTTP通信ごとに新しいnonceと正しい署名が必要です")
				return sceneResponse(http.StatusUnauthorized, `{"message":"invalid signature"}`), nil
			}
			seenNonces[nonce] = true
			// 2日目は名前の解決に成功した後、実行要求だけが時刻ずれで拒否される。
			if day == 1 && r.Method == http.MethodPost {
				offset = 5 * time.Minute
			}
			serverTime := time.Now().Add(offset)
			skew := serverTime.Sub(time.UnixMilli(stamp))
			if skew < -time.Minute || skew > time.Minute {
				rejected++
				response := sceneResponse(http.StatusUnauthorized, `{"message":"Unauthorized"}`)
				response.Header.Set("Date", serverTime.UTC().Format(http.TimeFormat))
				return response, nil
			}
			switch {
			case r.Method == http.MethodGet && r.URL.Path == "/v1.1/devices/hub/status":
				readings++
				return sceneResponse(200, `{"statusCode":100,"body":{"temperature":20}}`), nil
			case r.Method == http.MethodGet && r.URL.Path == "/v1.1/scenes":
				return sceneResponse(200, `{"statusCode":100,"body":[{"sceneId":"light","sceneName":"照明"}]}`), nil
			case r.Method == http.MethodPost && r.URL.Path == "/v1.1/scenes/light/execute":
				executed++
				return sceneResponse(200, `{"statusCode":100,"body":{}}`), nil
			default:
				t.Errorf("想定外のHTTP要求: %s %s", r.Method, r.URL.Path)
				return sceneResponse(404, `{}`), nil
			}
		})
		// 3日間、6時間ごとのセンサー取得と1日の最後のシーン実行を再現。
		for day = 0; day < 3; day++ {
			if day == 2 {
				offset = -4 * time.Minute
			} // 3日目は先にセンサー取得で時刻補正が必要
			for i := 0; i < 4; i++ {
				if _, err := client.GetStatus(t.Context(), "hub"); err != nil {
					t.Fatalf("day=%d reading=%d: %v", day, i, err)
				}
				time.Sleep(6 * time.Hour)
			}
			if _, err := scene.Run(t.Context(), map[string]any{"scene_name": "照明"}); err != nil {
				t.Fatalf("day=%d scene: %v", day, err)
			}
			if executed != day+1 {
				t.Fatalf("day=%d: シーンの実行が重複したか欠落した: %d", day, executed)
			}
		}
		if readings != 12 || executed != 3 || rejected != 2 || len(seenNonces) != 20 {
			t.Fatalf("センサー取得=%d シーン実行=%d 署名時刻拒否=%d 通信回数=%d", readings, executed, rejected, len(seenNonces))
		}
	})
}
