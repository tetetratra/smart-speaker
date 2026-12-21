package switchbot

import (
	"context"
	"encoding/json"
	"fmt"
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
- switchbot_motionの記録は、人感センサーが、動きのない状態のあとで人の動きを検知したときに届きます。`

// webhookEvent は SwitchBot から届く Webhook の本文のうち、使う項目。
// 仕様: https://github.com/OpenWonderLabs/SwitchBotAPI/blob/main/devices/sensors/motion-sensor.md
type webhookEvent struct {
	Context struct {
		DeviceType     string `json:"deviceType"`
		DeviceMac      string `json:"deviceMac"`
		DetectionState string `json:"detectionState"`
	} `json:"context"`
}

// motionWebhookHandler は、SwitchBot の Webhook を受け、人感センサーが人を検知した通知だけを記録にして会話へ入れる。
//
// SwitchBot の Webhook はアカウントのすべての機器の通知を同じ URL へ送るので、Hub 2 などの通知も届く。
// 検知がなくなった通知（NOT_DETECTED）は会話に要らないので捨てる。
// 捨てた通知にも 200 を返す（SwitchBot に失敗と受け取られないように）。
//
// 通知には機器の名前がないので、names（deviceId から名前を引く表）で引き、どこで検知したかを記録に入れる。
// 通知の deviceMac はデバイス一覧の deviceId と同じ値（実機で確認）。表にない機器（起動後に足したものなど）は名前なしにする。
func motionWebhookHandler(deliver func(context.Context, types.ConversationInput) error, names map[string]string, now func() time.Time) http.HandlerFunc {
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
		title, text := "人を検知", "人感センサーが人を検知しました。"
		var metadata map[string]any
		if name := names[event.Context.DeviceMac]; name != "" {
			title = fmt.Sprintf("人を検知（%s）", name)
			text = fmt.Sprintf("%sが人を検知しました。", name)
			metadata = map[string]any{"device_name": name}
		}
		input := types.ConversationInput{
			Record: types.ConversationRecord{
				ID:        "switchbot/" + uuid.NewString(),
				Role:      types.RoleSystem,
				Source:    MotionSource,
				Title:     title,
				Text:      text,
				Metadata:  metadata,
				CreatedAt: now(),
				External:  true,
			},
			ConversationFlags: types.ConversationFlags{Subscribable: true, RetainTitleOnly: true},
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
