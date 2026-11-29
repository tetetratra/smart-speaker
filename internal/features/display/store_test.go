package display

import (
	"context"
	"reflect"
	"testing"
)

func names(s *Store) []string {
	var out []string
	for _, d := range s.Snapshot() {
		out = append(out, d.Name)
	}
	return out
}

// 選ばれた端末が接続していなければ、最後に接続した端末が受け持ち、選んだ端末が接続したら戻る。
func TestActiveFollowsSelectionAndFallsBackToLastJoined(t *testing.T) {
	s := NewStore()
	if s.Active() != "" {
		t.Fatal("誰も接続していなければ受け持つ端末はいません")
	}
	s.Join("ws-1", "SE")
	s.Join("ws-2", "16e")
	if s.Active() != "ws-2" {
		t.Fatalf("選択がなければ最後に接続した端末: %s", s.Active())
	}
	if err := s.Select("SE"); err != nil || s.Active() != "ws-1" {
		t.Fatal(err, s.Active())
	}
	s.Leave("ws-1")
	if s.Active() != "ws-2" {
		t.Fatalf("選んだ端末が切断したら最後に接続した端末: %s", s.Active())
	}
	s.Join("ws-3", "SE")
	if s.Active() != "ws-3" {
		t.Fatalf("選んだ端末が接続し直したら戻ります: %s", s.Active())
	}
	if err := s.Select("Pixel"); err == nil {
		t.Fatal("接続していない端末は選べません")
	}
	if s.Active() != "ws-3" {
		t.Fatal("選べなかったときは選択を変えません")
	}
}

// 名前が重なったら、後から名乗った接続が元の名前を取り、前の持ち主に番号を付け直す。
// 切断に気づけていない古い接続が残っていても、選択が新しい接続に付くようにするため。
func TestNewerConnectionTakesDuplicatedName(t *testing.T) {
	s := NewStore()
	s.Join("ws-1", "iPhone")
	if err := s.Select("iPhone"); err != nil {
		t.Fatal(err)
	}
	if got := s.Join("ws-2", "iPhone"); got != "iPhone" {
		t.Fatalf("後から名乗った接続が元の名前を取ります: %s", got)
	}
	s.Join("ws-3", "iPhone")
	if got, want := names(s), []string{"iPhone (2)", "iPhone (3)", "iPhone"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("names = %v, want %v", got, want)
	}
	if s.Active() != "ws-3" {
		t.Fatalf("選択は元の名前を取った最新の接続に付きます: %s", s.Active())
	}
}

// 選ばれていた端末の名前を替えたら、選択も新しい名前に付いていく。
func TestRenameKeepsSelection(t *testing.T) {
	s := NewStore()
	s.Join("ws-1", "iPhone")
	s.Join("ws-2", "Mac")
	if err := s.Select("iPhone"); err != nil {
		t.Fatal(err)
	}
	if got := s.Rename("ws-1", "SE"); got != "SE" {
		t.Fatal(got)
	}
	if s.Active() != "ws-1" {
		t.Fatalf("名前を替えても選択は外れません: %s", s.Active())
	}
	if got := s.Rename("ws-9", "Pixel"); got != "" {
		t.Fatal("接続していない端末の名前は替えません")
	}
}

func TestSubscribeNotifiesChanges(t *testing.T) {
	s := NewStore()
	changed, unsubscribe := s.Subscribe()
	defer unsubscribe()
	s.Join("ws-1", "SE")
	select {
	case <-changed:
	default:
		t.Fatal("接続を通知していません")
	}
}

func TestNameFromUserAgent(t *testing.T) {
	for ua, want := range map[string]string{
		"Mozilla/5.0 (iPhone; CPU iPhone OS 18_0 like Mac OS X) AppleWebKit/605.1.15": "iPhone",
		"Mozilla/5.0 (Linux; Android 14; Pixel 8) AppleWebKit/537.36":                 "Android",
		"Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/605.1.15":        "Mac",
		"curl/8.0": "端末",
	} {
		if got := NameFromUserAgent(ua); got != want {
			t.Fatalf("NameFromUserAgent(%q) = %q, want %q", ua, got, want)
		}
	}
}

func TestToolListsAndSelectsDisplay(t *testing.T) {
	s := NewStore()
	s.Join("ws-1", "SE")
	s.Join("ws-2", "16e")
	list, selectTool := &Tool{Store: s, ReadOnly: true}, &Tool{Store: s}
	got, err := list.Run(context.Background(), map[string]any{})
	want := map[string]any{"displays": []map[string]any{{"name": "SE", "active": false}, {"name": "16e", "active": true}}}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatal(got, err)
	}
	if _, err := selectTool.Run(context.Background(), map[string]any{"name": "SE"}); err != nil || s.Active() != "ws-1" {
		t.Fatal(err, s.Active())
	}
	for _, args := range []map[string]any{{}, {"name": 1}, {"name": "SE", "force": true}, {"name": "Pixel"}} {
		if _, err := selectTool.Run(context.Background(), args); err == nil {
			t.Fatal("不正な引数を受理しました", args)
		}
	}
	if _, err := list.Run(context.Background(), map[string]any{"name": "SE"}); err == nil {
		t.Fatal("list_displayは引数を受け付けません")
	}
}
