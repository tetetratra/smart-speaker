package display

import (
	"net/http/httptest"
	"testing"
)

func TestIdentityIsNotPublicSelectionID(t *testing.T) {
	key := "11111111-1111-4111-8111-111111111111"
	s := NewStore()
	s.Register("old", key, "iPhone")
	s.SetAvailable("old", Voice, true)
	public := s.Routes("").Devices[0].ID
	if public == key || Key(public) != "" {
		t.Fatal("端末の内部キーを公開した")
	}
	if err := s.SelectFeature(Voice, public); err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest("GET", "/ws/chat?device_key="+public, nil)
	spoof, _ := RequestIdentity(r)
	if spoof != "" {
		t.Fatal("公開選択IDで既存端末を名乗れた")
	}
	s.Register("new", spoof, "iPhone")
	s.SetAvailable("new", Voice, true)
	if s.Active() != "old" || len(s.Routes("").Devices) != 2 {
		t.Fatal("別接続が手動選択を奪った")
	}
}
