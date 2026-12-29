package globalstate

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
)

func TestStoreRestoreAndCompare(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	s, err := NewStore(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := s.Get("location"); ok {
		t.Fatal("未登録の値が存在する")
	}
	first, err := s.Set("location", json.RawMessage(`{"place":"自宅","detail":[true,null,1]}`))
	if err != nil || !first.Changed || first.Previous != nil {
		t.Fatal(first, err)
	}
	// オブジェクトの順序と空白は値の差とみなさない。
	same, err := s.Set("location", json.RawMessage(`{ "detail": [true, null, 1], "place": "自宅" }`))
	if err != nil || same.Changed || !same.State.UpdatedAt.Equal(first.State.UpdatedAt) {
		t.Fatal(same, err)
	}
	changed, err := s.Set("location", json.RawMessage(`null`))
	if err != nil || !changed.Changed || changed.Previous == nil || string(changed.Previous.Value) != string(first.State.Value) {
		t.Fatal(changed, err)
	}
	restored, err := NewStore(path)
	if err != nil {
		t.Fatal(err)
	}
	r, ok := restored.Get("location")
	if !ok || string(r.Value) != "null" || !r.UpdatedAt.Equal(changed.State.UpdatedAt) {
		t.Fatal(r, ok)
	}
	r.Value[0] = 'X'
	r, ok = restored.Get("location")
	if !ok || string(r.Value) != "null" {
		t.Fatal("読み取り元の変更が正本に反映された")
	}
	deleted, err := restored.Delete("location")
	if err != nil || !deleted {
		t.Fatal(deleted, err)
	}
	last, err := NewStore(path)
	if err != nil || len(last.Snapshot()) != 0 {
		t.Fatal(last, err)
	}
}

func TestConcurrentSameValueOnlyChangesOnce(t *testing.T) {
	s, err := NewStore(filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	var changes atomic.Int32
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			r, err := s.Set("location", json.RawMessage(`"外出中"`))
			if err != nil {
				t.Error(err)
			} else if r.Changed {
				changes.Add(1)
			}
		}()
	}
	wg.Wait()
	if changes.Load() != 1 {
		t.Fatal(changes.Load())
	}
}

func TestFailedWriteDoesNotChangeState(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	s, err := NewStore(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.Set("a", json.RawMessage(`false`)); err != nil {
		t.Fatal(err)
	}
	if err = os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err = os.Mkdir(path, 0700); err != nil {
		t.Fatal(err)
	}
	if _, err = s.Set("a", json.RawMessage(`true`)); err == nil {
		t.Fatal("保存失敗が通知されない")
	}
	if _, err = s.Delete("a"); err == nil {
		t.Fatal("削除失敗が通知されない")
	}
	r, ok := s.Get("a")
	if !ok || string(r.Value) != "false" {
		t.Fatal(r, ok)
	}
}

func TestToolNullAndMissingValue(t *testing.T) {
	s, err := NewStore(filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	set := &Tool{Store: s, Operation: "set_global_state"}
	if _, err = set.Run(t.Context(), map[string]any{"key": "x"}); err == nil {
		t.Fatal("valueの省略が成功")
	}
	for _, args := range []map[string]any{{"key": " ", "value": 1}, {"key": "x", "value": 1, "other": 1}} {
		if _, err = set.Run(t.Context(), args); err == nil {
			t.Fatalf("不正な引数: %v", args)
		}
	}
	get := &Tool{Store: s, Operation: "get_global_state"}
	out, err := get.Run(t.Context(), map[string]any{"key": "x"})
	if err != nil || out["found"] != false {
		t.Fatal(out, err)
	}
	out, err = set.Run(t.Context(), map[string]any{"key": "x", "value": nil})
	if err != nil || out["changed"] != true {
		t.Fatal(out, err)
	}
	out, err = get.Run(t.Context(), map[string]any{"key": "x"})
	if err != nil || out["found"] != true || string(out["state"].(Record).Value) != "null" {
		t.Fatal(out, err)
	}
}
