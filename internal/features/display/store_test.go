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
func TestActiveFollowsSelectionAndResetsAfterDisconnect(t *testing.T) {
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
	if s.Routes("").Features[Voice].Selected != "" {
		t.Fatal("切断後は自動へ戻す")
	}
	s.Join("ws-3", "SE")
	if s.Active() != "ws-3" {
		t.Fatalf("再接続は自動で最新になります: %s", s.Active())
	}
	if err := s.Select("Pixel"); err == nil {
		t.Fatal("接続していない端末は選べません")
	}
	if s.Active() != "ws-3" {
		t.Fatal("選べなかったときは選択を変えません")
	}
}

// 名前が重なったら、後から名乗った接続が元の名前を取り、前の持ち主に番号を付け直す。
// 同じ名前の別端末を手動選択から取り違えない。
func TestNewerConnectionTakesDuplicatedName(t *testing.T) {
	s := NewStore()
	s.Join("ws-1", "iPhone")
	if err := s.Select("iPhone"); err != nil {
		t.Fatal(err)
	}
	s.Join("ws-2", "iPhone")
	s.Join("ws-3", "iPhone")
	if got, want := names(s), []string{"iPhone (2)", "iPhone (3)", "iPhone"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("names = %v, want %v", got, want)
	}
	if s.Active() != "ws-1" {
		t.Fatalf("選択は同名の別端末に移らない: %s", s.Active())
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
	s.Rename("ws-1", "SE")
	if s.Active() != "ws-1" {
		t.Fatalf("名前を替えても選択は外れません: %s", s.Active())
	}
	s.Rename("ws-9", "Pixel")
	if got, want := names(s), []string{"SE", "Mac"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("接続していない端末の名前は替えません: %v", got)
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

func TestCommonRoutesRankSelectionAndReset(t *testing.T) {
	s := NewStore()
	s.Register("phone-chat", "phone", "iPhone")
	s.SetAvailable("phone-chat", Voice, true)
	s.Register("chrome-voice", "pc", "miniPC")
	s.SetAvailable("chrome-voice", Voice, true)
	s.Register("chrome-browser", "pc", "miniPC")
	s.SetAvailable("chrome-browser", Browser, true)
	s.Register("mac-chat", "mac", "Mac")
	s.SetAvailable("mac-chat", Screen, true)
	s.SetAvailable("phone-chat", Screen, true)
	r := s.Routes("phone-chat")
	if len(r.Devices) != 3 || !r.Devices[2].Self || r.Devices[2].ID == "phone" || r.Devices[0].Name != "Mac" || r.Devices[1].Name != "miniPC" {
		t.Fatal(r)
	}
	if r.Devices[2].Priorities[Voice] != 2 || r.Devices[2].Priorities[Screen] != 2 || r.Devices[1].Priorities[Voice] != 1 || r.Devices[1].Priorities[Browser] != 1 || r.Devices[0].Priorities[Screen] != 1 {
		t.Fatal(r)
	}
	if s.Active() != "chrome-voice" || s.Resolve(Screen) != "mac-chat" || s.Resolve(Browser) != "chrome-browser" {
		t.Fatal(r)
	}
	if err := s.SelectFeature(Screen, publicID("phone")); err != nil {
		t.Fatal(err)
	}
	if err := s.SelectFeature(Voice, publicID("phone")); err != nil {
		t.Fatal(err)
	}
	if err := s.SelectFeature(Browser, publicID("phone")); err == nil {
		t.Fatal("未対応端末を選べた")
	}
	s.Register("new-mac", "new", "別Mac")
	s.SetAvailable("new-mac", Screen, true)
	s.SetAvailable("new-mac", Voice, true)
	if s.Resolve(Screen) != "phone-chat" || s.Active() != "phone-chat" {
		t.Fatal("手動選択が後から接続した端末に奪われた")
	}
	s.SetAvailable("phone-chat", Screen, false)
	if s.Routes("").Features[Screen].Selected != "" || s.Resolve(Screen) != "new-mac" {
		t.Fatal("権限OFF後に自動へ戻らない")
	}
	if s.Active() != "phone-chat" {
		t.Fatal("音声の選択まで変わった")
	}
	s.Leave("phone-chat")
	r = s.Routes("")
	if len(r.Devices) != 3 || r.Features[Voice].Selected != "" || s.Active() != "new-mac" {
		t.Fatal(r)
	}
	s.Register("reconnected", "phone", "iPhone")
	s.SetAvailable("reconnected", Voice, true)
	if s.Routes("").Features[Voice].Selected != "" {
		t.Fatal("再接続で手動選択が復活した")
	}
	s.SetAvailable("reconnected", Screen, true)
	if s.Resolve(Screen) != "reconnected" {
		t.Fatal("再接続した画面の自動選択")
	}
	s.Leave("chrome-browser")
	if s.Resolve(Browser) != "" || len(s.Routes("").Devices) != 4 {
		t.Fatal("片方の通信が切れて端末全体を消した")
	}
}

func TestIdentifyBrowserAndAudioSameDevice(t *testing.T) {
	s := NewStore()
	s.Register("web", "web", "Mac")
	s.SetAvailable("web", Voice, true)
	s.Register("ext", "ext", "Chrome")
	s.SetAvailable("ext", Browser, true)
	if err := s.SelectFeature(Voice, publicID("web")); err != nil {
		t.Fatal(err)
	}
	s.Identify("web", "ext")
	r := s.Routes("web")
	if len(r.Devices) != 1 || r.Devices[0].Priorities[Voice] != 1 || r.Devices[0].Priorities[Browser] != 1 || r.Features[Voice].Selected != publicID("ext") {
		t.Fatal(r)
	}
	s.Leave("web")
	if r := s.Routes(""); len(r.Devices) != 1 || r.Features[Voice].Selected != "" || r.Features[Browser].Active != publicID("ext") {
		t.Fatal(r)
	}
}

func TestRoutesNewestConnectionFirstEvenForMergedDevice(t *testing.T) {
	s := NewStore()
	s.Register("old-a", "a", "A")
	s.Register("b", "b", "B")
	s.Register("new-a", "a", "A")
	s.SetAvailable("old-a", Voice, true)
	s.SetAvailable("b", Voice, true)
	s.SetAvailable("new-a", Browser, true)
	r := s.Routes("b")
	if len(r.Devices) != 2 || r.Devices[0].Name != "A" || r.Devices[1].Name != "B" || !r.Devices[1].Self {
		t.Fatal(r)
	}
	// 列順は最新の全接続、機能ごとの優先順位はその機能を提供する接続の新しい順。
	if r.Devices[0].Priorities[Voice] != 2 || r.Devices[1].Priorities[Voice] != 1 {
		t.Fatal(r)
	}
	s.Leave("new-a")
	if r := s.Routes("b"); r.Devices[0].Name != "B" || r.Devices[1].Name != "A" {
		t.Fatal(r)
	}
}
