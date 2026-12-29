// Package statefile は、各Storeが既存のファイル形式で状態を復元し、置き換えるための共通処理を提供する。
// 何を保存するか、エラー時にメモリの値を戻すかはStoreが決める。
package statefile

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
)

// ReadJSON は保存済みのJSONを読み込む。ファイルがない場合もerrとして返し、既定値の扱いは呼び出し元に任せる。
func ReadJSON(path string, v any) error {
	raw, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, v)
}

// WriteJSON は整形したJSONでファイルを原子的に置き換える。
// sync は従来書き込みを同期していたStoreで指定する。
func WriteJSON(path string, v any, sync bool) error {
	raw, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	return Replace(path, raw, sync)
}

// Replace は同じディレクトリに一時ファイルを作り、書き込みとcloseが成功した後だけ置き換える。
// 一時ファイルと保存先の権限は0600、未作成のディレクトリは0700とする。
func Replace(path string, raw []byte, sync bool) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".state-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(raw)
	if err == nil && sync {
		err = f.Sync()
	}
	if err = errors.Join(err, f.Close()); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}
