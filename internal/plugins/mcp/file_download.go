package mcp

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/tetetratra/smart-speaker/internal/resultfile"
	"github.com/tetetratra/smart-speaker/internal/tools"
)

const (
	fileDownloadName    = "fetch_file"
	fileDownloadTimeout = 60 * time.Second
	fileDownloadTTL     = time.Hour
	maxDownloadBytes    = 256 * 1024 * 1024
	fileSizeLimiter     = "/usr/bin/prlimit"
)

var (
	opaqueFileID = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_-]{0,255}$`)
	tokenEnvName = regexp.MustCompile(`^([A-Z][A-Z0-9_]*_)?TOKEN$`)
	templateFlag = regexp.MustCompile(`^--[A-Za-z][A-Za-z0-9_-]*=$`)
)

// FileDownloadConfig chooses a trusted local download command. Only the file ID
// is supplied by the model; program, flags, OAuth server and destination are not.
type FileDownloadConfig struct {
	Command        string   `yaml:"command"`
	Args           []string `yaml:"args"`
	AccessTokenEnv string   `yaml:"access_token_env"`
	MaxBytes       int64    `yaml:"max_bytes"`
}

func (c FileDownloadConfig) validate() error {
	if !filepath.IsAbs(c.Command) || filepath.Clean(c.Command) != c.Command {
		return errors.New("command には本体から実行するファイルの絶対パスを指定してください")
	}
	if !tokenEnvName.MatchString(c.AccessTokenEnv) {
		return errors.New("access_token_env には TOKEN または _TOKEN で終わる環境変数名を指定してください")
	}
	if c.MaxBytes <= 0 || c.MaxBytes > maxDownloadBytes {
		return fmt.Errorf("max_bytes には 1 から %d までを指定してください", maxDownloadBytes)
	}
	_, err := c.arguments("file", "/file")
	return err
}

func (c FileDownloadConfig) arguments(id, destination string) ([]string, error) {
	args := make([]string, 0, len(c.Args))
	nID, nDestination := 0, 0
	for _, arg := range c.Args {
		value, prefix := "", ""
		switch {
		case strings.HasSuffix(arg, "{file_id}"):
			nID++
			value, prefix = id, strings.TrimSuffix(arg, "{file_id}")
		case strings.HasSuffix(arg, "{destination}"):
			nDestination++
			value, prefix = destination, strings.TrimSuffix(arg, "{destination}")
		default:
			if strings.ContainsAny(arg, "{}") {
				return nil, errors.New("args の置換変数は {file_id} と {destination} だけ使えます")
			}
			args = append(args, arg)
			continue
		}
		if prefix != "" && !templateFlag.MatchString(prefix) {
			return nil, errors.New("args の置換変数は引数全体か --名前= の直後に置いてください")
		}
		args = append(args, prefix+value)
	}
	if nID != 1 || nDestination != 1 {
		return nil, errors.New("args には {file_id} と {destination} を1回ずつ指定してください")
	}
	return args, nil
}

type fileDownloadTool struct {
	name    string
	server  *server
	dir     string
	active  chan struct{}
	execute func(context.Context, FileDownloadConfig, string, string, string) error
}

func (t *fileDownloadTool) Name() string { return t.name }

func (t *fileDownloadTool) Definition() map[string]any {
	return map[string]any{
		"type": "function", "name": t.name, "strict": true,
		"tags":        []string{"MCP", t.server.name},
		"description": "この接続先で取得したファイル ID を指定して原本を取得します。本文の代わりに隔離シェルで読める一時ファイルの file_path と size_bytes を返します。",
		"parameters": map[string]any{
			"type": "object", "additionalProperties": false,
			"properties": map[string]any{"file_id": map[string]any{"type": "string", "description": "この接続先の検索またはファイル情報が返した ID。URL ではありません。"}},
			"required":   []string{"file_id"},
		},
	}
}

func (t *fileDownloadTool) Run(ctx context.Context, args map[string]any) (map[string]any, error) {
	id, ok := args["file_id"].(string)
	if !ok || len(args) != 1 || !opaqueFileID.MatchString(id) {
		return nil, errors.New("この接続先のファイル ID だけを指定してください")
	}
	if err := t.server.allowToolCall(ctx, fileDownloadName, args); err != nil {
		return nil, err
	}
	select {
	case t.active <- struct{}{}:
		defer func() { <-t.active }()
	default:
		return nil, errors.New("別のファイルを取得中です")
	}
	ctx, cancel := context.WithTimeout(ctx, fileDownloadTimeout)
	defer cancel()
	// OAuth の取得・更新を既存クライアントに任せる。別の接続先の認可は使わない。
	token, err := t.server.oauth.token(ctx, t.server.name)
	if err != nil {
		return nil, err
	}
	ref, err := t.download(ctx, id, token.AccessToken)
	if err != nil {
		return nil, err
	}
	return map[string]any{"file_path": ref.FilePath, "size_bytes": ref.SizeBytes}, nil
}

func (t *fileDownloadTool) download(ctx context.Context, id, token string) (resultfile.Reference, error) {
	cfg := *t.server.cfg.FileDownload
	// 取得途中のファイルは隔離シェルの非 root ユーザーから読めない。
	stage, err := os.MkdirTemp(t.dir, ".partial-")
	if err != nil {
		return resultfile.Reference{}, errors.New("ファイルの一時保存先を作れません")
	}
	defer func() { _ = os.RemoveAll(stage) }()
	dest := filepath.Join(stage, "body")
	if err := t.execute(ctx, cfg, id, dest, token); err != nil {
		return resultfile.Reference{}, err
	}
	info, err := os.Lstat(dest)
	if err != nil || !info.Mode().IsRegular() || info.Size() <= 0 {
		return resultfile.Reference{}, errors.New("取得したファイルがありません")
	}
	if info.Size() > cfg.MaxBytes {
		return resultfile.Reference{}, fmt.Errorf("ファイルが上限の %d バイトを超えています", cfg.MaxBytes)
	}
	if ctx.Err() != nil {
		return resultfile.Reference{}, ctx.Err()
	}
	if err := os.Chmod(dest, 0o644); err != nil {
		return resultfile.Reference{}, errors.New("隔離シェル向けの読み取り権限に変更できません")
	}
	// 取得先が持つ更新時刻ではなく、本体に保存した時刻から1時間で削除する。
	now := time.Now()
	if err := os.Chtimes(dest, now, now); err != nil {
		return resultfile.Reference{}, errors.New("取得時刻を記録できません")
	}
	// 同じボリューム内で書き終わったファイルだけを公開する。既存のファイルは置き換えない。
	final := filepath.Join(t.dir, "file-"+strings.TrimPrefix(filepath.Base(stage), ".partial-"))
	if err := os.Link(dest, final); err != nil {
		return resultfile.Reference{}, errors.New("取得したファイルを公開できません")
	}
	time.AfterFunc(fileDownloadTTL, func() { _ = os.Remove(final) })
	return resultfile.Reference{FilePath: final, SizeBytes: info.Size()}, nil
}

func runFileDownload(ctx context.Context, cfg FileDownloadConfig, id, dest, token string) error {
	args, err := cfg.arguments(id, dest)
	if err != nil {
		return err
	}
	// Linux の RLIMIT_FSIZE を取得プロセスにだけ課す。成功後の確認だけでは
	// 取得中にディスクを使い切るので、上限を超える書き込みを OS に止めてもらう。
	size := strconv.FormatInt(cfg.MaxBytes, 10)
	argv := append([]string{"--fsize=" + size + ":" + size, "--", cfg.Command}, args...)
	cmd := exec.CommandContext(ctx, fileSizeLimiter, argv...)
	cmd.Dir = filepath.Dir(dest)
	cmd.Env = []string{"PATH=/usr/bin:/bin", "HOME=" + cmd.Dir, "XDG_CONFIG_HOME=" + cmd.Dir, cfg.AccessTokenEnv + "=" + token}
	// 標準出力やエラー出力にファイル内容や認可情報があっても会話履歴やログへ出さない。
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return errors.New("ファイル取得が中断されました")
		}
		if st, statErr := os.Lstat(dest); statErr == nil && st.Size() >= cfg.MaxBytes {
			return fmt.Errorf("ファイルが上限の %d バイトを超えています", cfg.MaxBytes)
		}
		return errors.New("ファイル取得に失敗しました。接続先の認可とファイルの権限を確認してください")
	}
	return nil
}

// 再起動で掃除のタイマーが消えても、期限切れのダウンロードは残し続けない。
func resumeFileDownloadCleanup(dir string, now time.Time) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, entry := range entries {
		path := filepath.Join(dir, entry.Name())
		switch {
		case entry.IsDir() && strings.HasPrefix(entry.Name(), ".partial-"):
			_ = os.RemoveAll(path)
		case strings.HasPrefix(entry.Name(), "file-"):
			if info, err := entry.Info(); err == nil && info.Mode().IsRegular() {
				left := fileDownloadTTL - now.Sub(info.ModTime())
				if left <= 0 {
					_ = os.Remove(path)
				} else {
					time.AfterFunc(left, func() { _ = os.Remove(path) })
				}
			}
		}
	}
}

var _ tools.Handler = (*fileDownloadTool)(nil)
var _ tools.DefinitionProvider = (*fileDownloadTool)(nil)
