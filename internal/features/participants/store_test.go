package participants

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"testing"
)

func TestRegistrationPersistsAndListsOnce(t *testing.T) {
	path := filepath.Join(t.TempDir(), "participants.json")
	store, err := NewStore(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Register(" "); err == nil {
		t.Fatal("名前のない登録を受け付けました")
	}
	for _, name := range []string{"検証AI", "別のAI", "検証AI"} {
		if err := store.Register(name); err != nil {
			t.Fatal(err)
		}
	}
	restored, err := NewStore(path)
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	RegisterHTTP(mux, restored)
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest("GET", "/api/participants", nil))
	var response struct {
		Participants []string `json:"participants"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	if w.Code != 200 || !reflect.DeepEqual(response.Participants, []string{"検証AI", "別のAI"}) {
		t.Fatal(w.Code, response)
	}
}
