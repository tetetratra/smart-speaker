package wschat

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/tetetratra/smart-speaker/internal/states/conversationhistory"
	"github.com/tetetratra/smart-speaker/internal/types"
	"nhooyr.io/websocket"
)

// チャット画面の入力は、ユーザーの入力の記録（Source chat）にして記録係へ流し、会話の時計も進める。空の入力は無視する。
// 停止は頭脳AIへの打ち切りの知らせに、履歴の読み込みは頼んだ接続だけへの会話履歴の送信にする。
func TestChatMessages(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	history, err := conversationhistory.NewStore(filepath.Join(t.TempDir(), "history.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := history.Append(types.ConversationRecord{ID: "old", Role: types.RoleUser, Text: "おはよう", Source: types.RealtimeSource, CreatedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	stage := NewStage(mux, nil, history)
	stage.Run(ctx)
	defer stage.CloseFn()
	server := httptest.NewServer(mux)
	defer server.Close()
	conn, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(server.URL, "http")+"/ws/chat", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.CloseNow()
	write := func(message string) {
		t.Helper()
		if err := conn.Write(ctx, websocket.MessageText, []byte(message)); err != nil {
			t.Fatal(err)
		}
	}
	next := func() types.Event {
		t.Helper()
		select {
		case e := <-stage.Downstream:
			return e
		case <-ctx.Done():
			t.Fatal(ctx.Err())
			return nil
		}
	}

	write(`{"type":"chat_input","text":"   "}`)
	write(`{"type":"chat_input","text":" 明日の予定は？ "}`)
	input := next().(types.EventConversationInput).ConversationInput
	if input.Record.Role != types.RoleUser || input.Record.Source != types.ChatSource || input.Record.Text != "明日の予定は？" ||
		!strings.HasPrefix(input.Record.ID, "chat/") || input.Record.CreatedAt.IsZero() || !input.ModelAlreadyKnows || input.UserAlreadyKnows {
		t.Fatal(input)
	}
	if _, ok := next().(types.EventConversationActive); !ok {
		t.Fatal("会話の時計を進めていません")
	}

	write(`{"type":"chat_stop"}`)
	if _, ok := next().(types.EventBrainCancel); !ok {
		t.Fatal("停止を頭脳AIへ知らせていません")
	}

	write(`{"type":"load_history"}`)
	_, data, err := conn.Read(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var msg struct {
		Type    string       `json:"type"`
		Records []recordView `json:"records"`
	}
	if err := json.Unmarshal(data, &msg); err != nil {
		t.Fatal(err)
	}
	if msg.Type != "conversation_history" || len(msg.Records) != 1 || msg.Records[0].ID != "old" || msg.Records[0].Source != types.RealtimeSource {
		t.Fatal(string(data))
	}
}
