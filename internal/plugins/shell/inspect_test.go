package shell

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/tetetratra/smart-speaker/internal/plugin"
)

func TestInspectionWithoutConfiguredRunner(t *testing.T) {
	t.Setenv("SPEAKER_SHELL_SOCKET", "")
	p, err := New(plugin.Deps{})
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	p.RegisterHTTP(mux)
	for route, want := range map[string]int{
		"/api/shell/status": 200, "/api/shell/updates": 404,
		"/api/shell/status?path=/tmp": 400, "/api/shell/updates?path=/tmp": 404,
	} {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest(http.MethodGet, route, nil))
		if w.Code != want || (want != 404 && w.Header().Get("Cache-Control") != "no-store") {
			t.Fatalf("%s: %d, %v", route, w.Code, w.Header())
		}
		if route == "/api/shell/status" && strings.TrimSpace(w.Body.String()) != `{"enabled":false}` {
			t.Fatal(w.Body.String())
		}
	}
}

func TestInspectionDoesNotFollowRunnerRedirectOrForwardCredentials(t *testing.T) {
	p, _ := testPlugin(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/inspect" || r.Method != http.MethodGet || r.Header.Get("Authorization") != "" || r.Header.Get("Cookie") != "" {
			t.Errorf("ランナーが受け取った要求: %s %s", r.Method, r.URL.Path)
		}
		http.Redirect(w, r, "http://elsewhere.invalid/", http.StatusTemporaryRedirect)
	}))
	mux := http.NewServeMux()
	p.RegisterHTTP(mux)
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/shell/status", nil)
	req.Header.Set("Cookie", "fictional=fixture")
	req.Header.Set("Authorization", "Bearer fictional")
	mux.ServeHTTP(w, req)
	if w.Code != http.StatusBadGateway || strings.Contains(w.Body.String(), "elsewhere") {
		t.Fatalf("失敗時に遷移先を転送しました: %d %q", w.Code, w.Body.String())
	}
}
