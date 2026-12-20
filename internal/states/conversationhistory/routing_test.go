package conversationhistory

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/tetetratra/smart-speaker/internal/types"
)

func TestRoutingRoundTripDistinguishesUnknownFromExplicitFalse(t *testing.T) {
	path := filepath.Join(t.TempDir(), "history.json")
	before, err := NewStore(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, record := range []types.ConversationRecord{
		{ID: "old", Text: "旧履歴"},
		{ID: "hidden", Routing: &types.ConversationRouting{}},
		{ID: "post", Routing: &types.ConversationRouting{RealtimeContext: true, Whiteboard: true}},
	} {
		if err := before.Append(record); err != nil {
			t.Fatal(err)
		}
	}
	raw, err := os.ReadFile(path)
	if err != nil || bytes.Count(raw, []byte(`"routing"`)) != 2 || !bytes.Contains(raw, []byte(`"brain_response":false`)) {
		t.Fatalf("%s (%v)", raw, err)
	}
	after, err := NewStore(path)
	if err != nil {
		t.Fatal(err)
	}
	got := after.Snapshot()
	if len(got) != 3 || got[0].Routing != nil || got[1].Routing == nil || *got[1].Routing != (types.ConversationRouting{}) ||
		!got[2].SharesWithRealtime() || !got[2].ShowsOnWhiteboard() || got[2].RequestsBrain() {
		t.Fatal(got)
	}
	got[2].Routing.Whiteboard = false
	if !after.Snapshot()[2].ShowsOnWhiteboard() {
		t.Fatal("スナップショットの変更が保存済み記録に波及した")
	}
}
