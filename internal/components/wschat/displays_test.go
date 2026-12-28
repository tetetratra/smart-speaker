package wschat

import (
	"context"
	"encoding/json"
	"github.com/tetetratra/smart-speaker/internal/features/screenupdates"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/tetetratra/smart-speaker/internal/features/display"
	"github.com/tetetratra/smart-speaker/internal/features/screenoperation"
	"github.com/tetetratra/smart-speaker/internal/types"
	"nhooyr.io/websocket"
)

type displayView struct {
	Name   string `json:"name"`
	Active bool   `json:"active"`
	Self   bool   `json:"self"`
}

// 接続した端末は cookie の名前（なければ User-Agent から作った名前）で一覧に載り、
// 画面から名前の変更と、会話の音声を受け持つ端末の選択ができる。一覧は変わるたびに各端末へ届く。
func TestDisplaysAreRegisteredAndSelectable(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	store := display.NewStore()
	mux := http.NewServeMux()
	records := make(chan types.ConversationInput, 4)
	operations := screenoperation.New(func(_ context.Context, input types.ConversationInput) error { records <- input; return nil })
	stage := NewStage(mux, store, operations, "", screenupdates.Config{}, nil)
	stage.Run(ctx)
	defer stage.CloseFn()
	server := httptest.NewServer(mux)
	defer server.Close()
	connect := func(header http.Header) *websocket.Conn {
		t.Helper()
		conn, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(server.URL, "http")+"/ws/chat", &websocket.DialOptions{HTTPHeader: header})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { conn.CloseNow() })
		return conn
	}
	// offer は、マイクを取れたあとに画面が送る。
	offer := func(conn *websocket.Conn) {
		t.Helper()
		if err := conn.Write(ctx, websocket.MessageText, []byte(`{"type":"webrtc.offer","sdp":"test"}`)); err != nil {
			t.Fatal(err)
		}
		select {
		case <-stage.Downstream:
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
	// read は、want と同じ一覧が届くまで読み進める。途中の変更の通知はまとめられることがある。
	read := func(conn *websocket.Conn, want []displayView) {
		t.Helper()
		var got []displayView
		for !reflect.DeepEqual(got, want) {
			_, data, err := conn.Read(ctx)
			if err != nil {
				t.Fatalf("一覧が届きません: got %v, want %v: %v", got, want, err)
			}
			var msg struct {
				Type     string        `json:"type"`
				Displays []displayView `json:"displays"`
			}
			if err := json.Unmarshal(data, &msg); err != nil {
				t.Fatal(err)
			}
			if msg.Type == "displays" {
				got = msg.Displays
			}
		}
	}
	send := func(conn *websocket.Conn, msg string) {
		t.Helper()
		if err := conn.Write(ctx, websocket.MessageText, []byte(msg)); err != nil {
			t.Fatal(err)
		}
	}

	se := connect(http.Header{"Cookie": {"display_name=" + "%E3%83%AA%E3%83%93%E3%83%B3%E3%82%B0"}}) // リビング
	// マイクを取れて offer を送るまでは一覧に載らない。
	read(se, []displayView{})
	offer(se)
	read(se, []displayView{{Name: "リビング", Active: true, Self: true}})
	phone := connect(http.Header{"User-Agent": {"Mozilla/5.0 (iPhone; CPU iPhone OS 18_0 like Mac OS X)"}})
	// 載る前でも一覧は届き、ほかの端末を選べる。
	read(phone, []displayView{{Name: "リビング", Active: true}})
	offer(phone)
	read(phone, []displayView{{Name: "リビング"}, {Name: "iPhone", Active: true, Self: true}})
	read(se, []displayView{{Name: "リビング", Self: true}, {Name: "iPhone", Active: true}})

	send(phone, `{"type":"select_display","name":"リビング","manual":true}`)
	read(phone, []displayView{{Name: "リビング", Active: true}, {Name: "iPhone", Self: true}})
	select {
	case <-records:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	// 旧拡張による自動要求は手動選択を上書きしない。
	send(phone, `{"type":"select_display","name":"iPhone"}`)
	send(phone, `{"type":"set_display_name","name":"iPhone"}`)
	read(phone, []displayView{{Name: "リビング", Active: true}, {Name: "iPhone", Self: true}})

	send(phone, `{"type":"select_display","name":"存在しない端末","manual":true}`)
	send(phone, `{"type":"select_display","name":"iPhone","manual":true}`)
	read(phone, []displayView{{Name: "リビング"}, {Name: "iPhone", Active: true, Self: true}})
	select {
	case record := <-records:
		if record.Title != "会話端末の変更" || !strings.Contains(record.TextRecord().Text, "iPhone") {
			t.Fatal(record)
		}
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	send(phone, `{"type":"select_display","name":"リビング","manual":true}`)
	send(phone, `{"type":"set_display_name","name":" 寝室 "}`)
	read(se, []displayView{{Name: "リビング", Active: true, Self: true}, {Name: "寝室"}})
	select {
	case <-records:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	// 空の名前に戻したら、User-Agent から作った名前に戻る。
	send(phone, `{"type":"set_display_name","name":""}`)
	read(se, []displayView{{Name: "リビング", Active: true, Self: true}, {Name: "iPhone"}})

	// 切断した端末は一覧から外れ、選んだ端末がいなければ残った端末が受け持つ。
	se.CloseNow()
	read(phone, []displayView{{Name: "iPhone", Active: true, Self: true}})
	phone.CloseNow()
	select {
	case record := <-records:
		t.Fatal("自動選択・失敗・名前変更も記録しました", record)
	default:
	}
}
