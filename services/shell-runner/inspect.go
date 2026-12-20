package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/tetetratra/smart-speaker/internal/shellinspect"
	"golang.org/x/sys/unix"
)

const (
	configBytes   = 16 << 10
	manifestBytes = 128 << 10
	snapshotWait  = 2 * time.Second
	treeEntries   = 100 // 非表示にするものも走査数に含む。
	treeDepth     = 3
	profileLimit  = 80
)

type inspector struct {
	work, home, nixStore string
	mu                   sync.Mutex
	changed              chan struct{}
	scans                chan struct{}
	viewers              chan struct{}
}

func newInspector(work, home, nixStore string) *inspector {
	return &inspector{work: work, home: home, nixStore: nixStore, changed: make(chan struct{}), scans: make(chan struct{}, 2), viewers: make(chan struct{}, 8)}
}

// notify は実際に起動した子プロセスが終わったことだけを画面に知らせる。出力や実行結果は渡さない。
func (i *inspector) notify() {
	i.mu.Lock()
	defer i.mu.Unlock()
	close(i.changed)
	i.changed = make(chan struct{})
}

func (i *inspector) subscribe() <-chan struct{} {
	i.mu.Lock()
	defer i.mu.Unlock()
	return i.changed
}

func (i *inspector) register(mux *http.ServeMux) {
	mux.HandleFunc("GET "+shellinspect.StatusPath, i.status)
	mux.HandleFunc("GET "+shellinspect.UpdatesPath, i.updates)
}

func (i *inspector) status(w http.ResponseWriter, r *http.Request) {
	if r.URL.RawQuery != "" {
		http.Error(w, "unexpected query", http.StatusBadRequest)
		return
	}
	select {
	case i.scans <- struct{}{}:
		defer func() { <-i.scans }()
	default:
		http.Error(w, "inspection is busy", http.StatusTooManyRequests)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), snapshotWait)
	defer cancel()
	report := i.snapshot(ctx)
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(report)
}

func (i *inspector) updates(w http.ResponseWriter, r *http.Request) {
	if r.URL.RawQuery != "" {
		http.Error(w, "unexpected query", http.StatusBadRequest)
		return
	}
	select {
	case i.viewers <- struct{}{}:
		defer func() { <-i.viewers }()
	default:
		http.Error(w, "inspection is busy", http.StatusTooManyRequests)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-store")
	for {
		next := i.subscribe()
		// 最初の通知は、画面が現在の状態を取得するために送る。
		if _, err := fmt.Fprint(w, shellinspect.UpdateLine+"\n\n"); err != nil {
			return
		}
		if err := http.NewResponseController(w).Flush(); err != nil {
			return
		}
		select {
		case <-r.Context().Done():
			return
		case <-next:
		}
	}
}

func (i *inspector) snapshot(ctx context.Context) shellinspect.Status {
	report := shellinspect.Status{
		Enabled: true,
		Profile: i.profile(ctx),
		Volumes: []shellinspect.Volume{
			readVolume(ctx, i.work, "/workspace/work"),
			readVolume(ctx, i.home, "/workspace/home"),
		},
	}
	work, err := openDir(i.work)
	if err == nil {
		defer work.Close()
	}
	for _, name := range []string{"flake.nix", "shell.nix", "default.nix"} {
		entry := shellinspect.Config{Name: name, State: "unavailable"}
		if work != nil && ctx.Err() == nil {
			raw, truncated, err := readRegular(work, name, configBytes, true)
			switch {
			case errors.Is(err, fs.ErrNotExist):
				entry.State = "missing"
			case err == nil:
				if truncated {
					// 上限で途切れたUTF-8の1文字だけを省く。
					for last := len(raw) - 1; last >= 0 && len(raw)-last <= utf8.UTFMax; last-- {
						if utf8.RuneStart(raw[last]) {
							if !utf8.FullRune(raw[last:]) {
								raw = raw[:last]
							}
							break
						}
					}
				}
				if utf8.Valid(raw) {
					entry.State, entry.Content, entry.Truncated = "ready", string(raw), truncated
				}
			}
		}
		report.Configs = append(report.Configs, entry)
	}
	return report
}

func openDir(path string) (*os.File, error) {
	fd, err := unix.Open(path, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, err
	}
	return os.NewFile(uintptr(fd), path), nil
}

// openChild は親のディレクトリを開いたまま、その直下の名前だけを開く。表示中にシンボリックリンクへ差し替わってもたどらない。
func openChild(parent *os.File, name string, extraFlags int) (*os.File, error) {
	fd, err := unix.Openat(int(parent.Fd()), name, unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_CLOEXEC|extraFlags, 0)
	if err != nil {
		return nil, err
	}
	return os.NewFile(uintptr(fd), name), nil
}

func readRegular(dir *os.File, name string, limit int, singleLinkOnly bool) ([]byte, bool, error) {
	f, err := openChild(dir, name, unix.O_NONBLOCK)
	if err != nil {
		return nil, false, err
	}
	defer f.Close()
	var st unix.Stat_t
	if err := unix.Fstat(int(f.Fd()), &st); err != nil || st.Mode&unix.S_IFMT != unix.S_IFREG || (singleLinkOnly && st.Nlink != 1) {
		return nil, false, errors.New("not an allowed regular file")
	}
	data, err := io.ReadAll(io.LimitReader(f, int64(limit)+1))
	if len(data) > limit {
		return data[:limit], true, err
	}
	return data, false, err
}

func readVolume(ctx context.Context, root, label string) shellinspect.Volume {
	out := shellinspect.Volume{Path: label, State: "unavailable"}
	f, err := openDir(root)
	if err != nil {
		return out
	}
	defer f.Close()
	var tree strings.Builder
	tree.WriteString(label + "\n")
	budget := treeEntries
	out.Truncated = writeTree(ctx, f, &tree, "", treeDepth, &budget)
	out.State, out.Tree = "ready", tree.String()
	return out
}

func writeTree(ctx context.Context, parent *os.File, tree *strings.Builder, indent string, depth int, budget *int) bool {
	if ctx.Err() != nil || *budget <= 0 {
		return true
	}
	items, err := parent.ReadDir(*budget + 1)
	if err != nil && !errors.Is(err, io.EOF) {
		return true
	}
	truncated := len(items) > *budget
	if truncated {
		items = items[:*budget]
	}
	*budget -= len(items)
	items = filterVisible(items)
	for n, entry := range items {
		if ctx.Err() != nil {
			return true
		}
		mark, nextIndent := "├── ", indent+"│   "
		if n == len(items)-1 {
			mark, nextIndent = "└── ", indent+"    "
		}
		suffix := ""
		if entry.IsDir() {
			suffix = "/"
		}
		if entry.Type()&os.ModeSymlink != 0 {
			suffix = " [リンク]"
		}
		fmt.Fprintln(tree, indent+mark+displayName(entry.Name())+suffix)
		if !entry.IsDir() {
			continue
		}
		if depth == 1 || *budget <= 0 {
			truncated = true
			continue
		}
		child, err := openChild(parent, entry.Name(), unix.O_DIRECTORY)
		if err != nil {
			truncated = true
			continue
		}
		truncated = writeTree(ctx, child, tree, nextIndent, depth-1, budget) || truncated
		_ = child.Close()
	}
	return truncated
}

func filterVisible(entries []os.DirEntry) []os.DirEntry {
	visible := entries[:0]
	for _, entry := range entries {
		n := strings.ToLower(entry.Name())
		if strings.HasPrefix(n, ".") {
			continue
		}
		switch strings.TrimSuffix(n, filepath.Ext(n)) {
		case "secret", "secrets", "credentials", "token", "tokens", "config", "configs", "private", "id_rsa", "id_ed25519":
			continue
		}
		visible = append(visible, entry)
	}
	sort.Slice(visible, func(a, b int) bool { return visible[a].Name() < visible[b].Name() })
	return visible
}

// displayName は改行や制御文字でツリーの行を増やさない。リンク先は取得しない。
func displayName(name string) string {
	if !utf8.ValidString(name) || strings.ContainsFunc(name, func(r rune) bool { return !unicode.IsPrint(r) }) {
		name = strconv.QuoteToGraphic(name)
	}
	if len(name) > 160 {
		return strings.ToValidUTF8(name[:160], "") + "…"
	}
	return name
}

func (i *inspector) profile(ctx context.Context) *shellinspect.Profile {
	out := &shellinspect.Profile{State: "missing"}
	for _, path := range []string{".nix-profile", ".local/state/nix/profile"} {
		if ctx.Err() != nil {
			out.State = "unavailable"
			return out
		}
		// Nixが管理するプロファイルのリンクだけを解決する。ツリーのリンクはたどらない。
		target, err := filepath.EvalSymlinks(filepath.Join(i.home, path))
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		name := filepath.Base(target)
		hash := strings.TrimSuffix(name, "-profile")
		if err != nil || filepath.Dir(target) != i.nixStore || name == hash || len(hash) != 32 ||
			strings.Trim(hash, "0123456789abcdfghijklmnpqrsvwxyz") != "" {
			out.State = "unavailable"
			continue
		}
		if packages, truncated, err := profilePackages(i.nixStore, name); err == nil {
			out.State, out.Packages, out.Truncated = "ready", packages, truncated
			return out
		}
		out.State = "unavailable"
	}
	return out
}

func profilePackages(store, profile string) ([]string, bool, error) {
	dir, err := openDir(store)
	if err != nil {
		return nil, false, err
	}
	defer dir.Close()
	f, err := openChild(dir, profile, unix.O_DIRECTORY)
	if err != nil {
		return nil, false, err
	}
	defer f.Close()
	data, truncated, err := readRegular(f, "manifest.json", manifestBytes, false)
	if err != nil || truncated {
		return nil, false, errors.New("manifest is unavailable")
	}
	var manifest struct {
		Version  int `json:"version"`
		Elements map[string]struct {
			Active bool `json:"active"`
		} `json:"elements"`
	}
	// ランナーが使うNixの形式だけを読み、未知の形式は何も推測しない。
	if json.Unmarshal(data, &manifest) != nil || manifest.Version != 3 || manifest.Elements == nil {
		return nil, false, errors.New("unsupported profile manifest")
	}
	var packages []string
	for name, packageInfo := range manifest.Elements {
		if packageInfo.Active {
			packages = append(packages, displayName(name))
		}
	}
	sort.Strings(packages)
	if len(packages) > profileLimit {
		return packages[:profileLimit], true, nil
	}
	return packages, false, nil
}
