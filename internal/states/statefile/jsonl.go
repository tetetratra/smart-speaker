package statefile

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
)

// JSONL は追記型の状態ファイル。呼び出し元が1つの書き込み経路を持ち、
// Replayで復元後にAppendを行う。イベントの意味やエラー時の状態は呼び出し元が決める。
type JSONL struct {
	file *os.File
}

func OpenJSONL(path string) (*JSONL, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR|os.O_APPEND, 0600)
	if err != nil {
		return nil, err
	}
	return &JSONL{file: f}, nil
}

// ReplayJSONL は行単位で復元する。不正な行は通知して次の行に進み、読込自体のエラーは返す。
// 最大の行サイズは保存するイベントの仕様に従い呼び出し元が指定する。
func ReplayJSONL[T any](file *JSONL, maxLineBytes int, accept func(T), invalid func()) error {
	scan := bufio.NewScanner(file.file)
	scan.Buffer(make([]byte, min(4096, maxLineBytes)), maxLineBytes)
	for scan.Scan() {
		var record T
		if err := json.Unmarshal(scan.Bytes(), &record); err != nil {
			invalid()
			continue
		}
		accept(record)
	}
	return scan.Err()
}

func (f *JSONL) Append(v any) error {
	return json.NewEncoder(f.file).Encode(v)
}

func (f *JSONL) Close() error {
	return f.file.Close()
}
