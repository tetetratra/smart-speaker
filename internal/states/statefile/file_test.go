package statefile

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestWriteJSONReplacesAndUsesPrivatePermissions(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nested", "data.json")
	for _, v := range []string{"旧", "新"} {
		if err := WriteJSON(path, map[string]string{"value": v}, true); err != nil {
			t.Fatal(err)
		}
		var got map[string]string
		if err := ReadJSON(path, &got); err != nil || got["value"] != v {
			t.Fatal(got, err)
		}
	}
	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatal(info, err)
	}
	if err := WriteJSON(path, make(chan int), false); err == nil {
		t.Fatal("不正なJSONを保存した")
	}
	var got map[string]string
	if err := ReadJSON(path, &got); err != nil || got["value"] != "新" {
		t.Fatal(got, err)
	}
}

// 書き込みに失敗しても保存先のデータを破壊せず、一時ファイルは残さない。
func TestReplaceFailureCleansTemporaryFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "occupied")
	if err := os.Mkdir(path, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(path, "existing"), []byte("原本"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := Replace(path, []byte("更新"), false); err == nil {
		t.Fatal("置換できない保存先を更新した")
	}
	if raw, err := os.ReadFile(filepath.Join(path, "existing")); err != nil || string(raw) != "原本" {
		t.Fatal(string(raw), err)
	}
	files, err := os.ReadDir(dir)
	if err != nil || len(files) != 1 || files[0].Name() != "occupied" {
		t.Fatal(files, err)
	}
}

func TestJSONLReplayAndAppend(t *testing.T) {
	path := filepath.Join(t.TempDir(), "usage.jsonl")
	if err := os.WriteFile(path, []byte("{\"value\":1}\nbroken\n{\"value\":2}\n"), 0600); err != nil {
		t.Fatal(err)
	}
	file, err := OpenJSONL(path)
	if err != nil {
		t.Fatal(err)
	}
	type record struct {
		Value int `json:"value"`
	}
	var values []int
	invalid := 0
	if err := ReplayJSONL(file, 4096, func(r record) { values = append(values, r.Value) }, func() { invalid++ }); err != nil {
		t.Fatal(err)
	}
	if invalid != 1 || !reflect.DeepEqual(values, []int{1, 2}) {
		t.Fatal(values, invalid)
	}
	if err := file.Append(record{3}); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil || !strings.HasSuffix(string(raw), "{\"value\":3}\n") {
		t.Fatal(string(raw), err)
	}
}
