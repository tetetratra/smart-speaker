package switchbot

import (
	"context"
	"encoding/json"
	"log"
	"net/http"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/tetetratra/smart-speaker/internal/types"
)

// MotionSource は人感センサーが人を検知した記録の Source。スケジュールの trigger.source に指定できる。
const MotionSource = "switchbot_motion"

const motionInstructions = `## SwitchBotの人感センサー
- switchbot_motionの記録「人を検知しました。」は、人感センサーが、動きのない状態のあとで人の動きを検知したときに届きます。`

// webhookEvent は SwitchBot から届く Webhook の本文のうち、使う項目。
// 仕様: https://github.com/OpenWonderLabs/SwitchBotAPI/blob/main/devices/sensors/motion-sensor.md
type webhookEvent struct {
	Context struct {
		DeviceType     string `json:"deviceType"`
		DetectionState string `json:"detectionState"`
	} `json:"context"`
}

// motionWebhookHandler は、SwitchBot の Webhook を受け、人感センサーが人を検知した通知だけを記録にして会話へ入れる。
//
// SwitchBot の Webhook はアカウントのすべての機器の通知を同じ URL へ送るので、Hub 2 などの通知も届く。
// 検知がなくなった通知（NOT_DETECTED）は会話に要らないので捨てる。
// 捨てた通知にも 200 を返す（SwitchBot に失敗と受け取られないように）。
func motionWebhookHandler(deliver func(context.Context, types.ConversationInput) error, now func() time.Time) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		var event webhookEvent
		if err := json.NewDecoder(r.Body).Decode(&event); err != nil {
			http.Error(w, "invalid json", http.StatusBadRequest)
			return
		}
		if event.Context.DeviceType != "WoPresence" || event.Context.DetectionState != "DETECTED" {
			return
		}
		input := types.ConversationInput{
			Record: types.ConversationRecord{
				ID:        "switchbot/" + uuid.NewString(),
				Role:      types.RoleSystem,
				Source:    MotionSource,
				Title:     "人を検知",
				Text:      "人を検知しました。",
				CreatedAt: now(),
				External:  true,
			},
			Subscribable: true,
		}
		if err := deliver(r.Context(), input); err != nil {
			log.Printf("switchbot: 人感センサーの検知を会話へ届けられません: %v", err)
		}
	}
}

// ensureWebhook は、Webhook の送信先に url が登録されていなければ登録する。
// 登録に失敗したらログに残すだけにする（受け口は開いておき、登録は次の起動でやり直す）。
func ensureWebhook(parent context.Context, client *Client, url string) {
	ctx, cancel := context.WithTimeout(parent, 10*time.Second)
	defer cancel()
	// 送信先が1件も登録されていないと、照会は失敗（statusCode 190）になる（実機で確認）。
	// 失敗の理由を見分けられないので、照会に失敗しても登録は試す。
	urls, err := client.QueryWebhookURLs(ctx)
	if err != nil {
		log.Printf("switchbot: Webhook の送信先を照会できないため、登録を試します: %v", err)
	} else if slices.Contains(urls, url) {
		return
	}
	if err := client.SetupWebhook(ctx, url); err != nil {
		log.Printf("switchbot: Webhook の送信先を登録できません: %v", err)
		return
	}
	log.Println("switchbot: Webhook の送信先を登録しました")
}
