// Package display は端末の接続、利用可能な機能と機能ごとの選択先を管理する。
package display

import (
	"crypto/sha256"
	"fmt"
	"sort"
	"strings"
	"sync"
)

type Feature string

const (
	Voice   Feature = "voice"
	Screen  Feature = "screen"
	Browser Feature = "browser"
	Camera  Feature = "camera"
)

var features = []Feature{Voice, Screen, Browser, Camera}

type Device struct {
	ConnID, Name string
	Active       bool
}
type connection struct {
	id, key, name string
	order         uint64
	enabled       map[Feature]bool
}
type Endpoint struct {
	ID         string          `json:"id"`
	Name       string          `json:"name"`
	Priorities map[Feature]int `json:"priorities"`
	Self       bool            `json:"self"`
}
type Route struct {
	Selected string `json:"selected"`
	Active   string `json:"active"`
}
type Routes struct {
	Devices  []Endpoint        `json:"devices"`
	Features map[Feature]Route `json:"features"`
}
type Store struct {
	mu             sync.Mutex
	connections    []*connection
	next           uint64
	selected       map[Feature]string
	activeID       string
	activeRevision uint64
	subscribers    map[chan struct{}]struct{}
}

func NewStore() *Store { return &Store{selected: map[Feature]string{}} }

// Register は接続を登録する。同じ端末キーの複数の通信経路は同じ端末として扱う。
func (s *Store) Register(id, key, name string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.findLocked(id) != nil {
		return
	}
	if key == "" {
		key = id
	}
	for _, c := range s.connections {
		if c.key == key {
			name = c.name
			break
		}
	}
	// 別端末に同じ名前がある場合は既存の命名規則で区別する。
	if !s.hasKeyLocked(key) {
		s.claimNameLocked(key, name)
	}
	s.next++
	s.connections = append(s.connections, &connection{id: id, key: key, name: name, order: s.next, enabled: map[Feature]bool{}})
	s.notifyLocked()
}

func (s *Store) hasKeyLocked(key string) bool {
	for _, c := range s.connections {
		if c.key == key {
			return true
		}
	}
	return false
}
func (s *Store) findLocked(id string) *connection {
	for _, c := range s.connections {
		if c.id == id {
			return c
		}
	}
	return nil
}
func (s *Store) claimNameLocked(key, name string) {
	for _, c := range s.connections {
		if c.key != key && c.name == name {
			oldKey := c.key
			for n := 2; ; n++ {
				candidate := fmt.Sprintf("%s (%d)", name, n)
				found := false
				for _, d := range s.connections {
					if d.name == candidate {
						found = true
						break
					}
				}
				if !found {
					for _, d := range s.connections {
						if d.key == oldKey {
							d.name = candidate
						}
					}
					break
				}
			}
		}
	}
}

// Join は既存の音声接続の登録入口。共通ストアでは音声もひとつの機能として扱う。
func (s *Store) Join(id, name string) { s.Register(id, "", name); s.SetAvailable(id, Voice, true) }
func (s *Store) SetAvailable(id string, feature Feature, enabled bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if c := s.findLocked(id); c != nil && c.enabled[feature] != enabled {
		c.enabled[feature] = enabled
		s.notifyLocked()
	}
}
func (s *Store) Leave(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i, c := range s.connections {
		if c.id == id {
			s.connections = append(s.connections[:i], s.connections[i+1:]...)
			s.notifyLocked()
			return
		}
	}
}
func (s *Store) Rename(id, name string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if c := s.findLocked(id); c != nil {
		s.claimNameLocked(c.key, name)
		for _, d := range s.connections {
			if d.key == c.key {
				d.name = name
			}
		}
		s.notifyLocked()
	}
}

// Identify は同一Chromeのページと拡張の接続に共通のキーが判明した時に統合する。
func (s *Store) Identify(id, key string) {
	if key == "" {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	c := s.findLocked(id)
	if c == nil || c.key == key {
		return
	}
	old := c.key
	for _, d := range s.connections {
		if d.key == key {
			c.name = d.name
			break
		}
	}
	c.key = key
	// 同じ機能の選択が移動先でも有効な場合は維持する。
	for f, k := range s.selected {
		if k == old && c.enabled[f] {
			s.selected[f] = key
		}
	}
	s.notifyLocked()
}
func (s *Store) Select(name string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, c := range s.connections {
		if c.name == name && c.enabled[Voice] {
			s.selected[Voice] = c.key
			s.notifyLocked()
			return nil
		}
	}
	return fmt.Errorf("接続中の音声端末に「%s」はありません", name)
}

// SelectFeature は空文字なら自動、公開IDならその機能を提供中の端末を選択する。
func (s *Store) SelectFeature(f Feature, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	valid := false
	for _, candidate := range features {
		if f == candidate {
			valid = true
			break
		}
	}
	if !valid {
		return fmt.Errorf("未対応の端末機能: %s", f)
	}
	key := ""
	if id != "" {
		for _, c := range s.connections {
			if publicID(c.key) == id && c.enabled[f] {
				key = c.key
				break
			}
		}
		if key == "" {
			return fmt.Errorf("選択した端末で機能を利用できません")
		}
	}
	if s.selected == nil {
		s.selected = map[Feature]string{}
	}
	s.selected[f] = key
	s.notifyLocked()
	return nil
}
func (s *Store) resolveLocked(f Feature, key string) *connection {
	var found *connection
	for _, c := range s.connections {
		if c.enabled[f] && (key == "" || key == c.key) && (found == nil || c.order > found.order) {
			found = c
		}
	}
	return found
}
func (s *Store) Resolve(f Feature) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if c := s.resolveLocked(f, s.selected[f]); c != nil {
		return c.id
	}
	return ""
}
func (s *Store) Active() string { return s.Resolve(Voice) }
func (s *Store) ActiveSelection() (string, uint64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.activeID, s.activeRevision
}
func (s *Store) Snapshot() []Device {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []Device{}
	for _, c := range s.connections {
		if c.enabled[Voice] && s.resolveLocked(Voice, c.key) == c {
			out = append(out, Device{ConnID: c.id, Name: c.name, Active: c.id == s.activeID})
		}
	}
	return out
}
func (s *Store) Routes(self string) Routes {
	s.mu.Lock()
	defer s.mu.Unlock()
	r := Routes{Devices: []Endpoint{}, Features: map[Feature]Route{}}
	indices := map[string]int{}
	selfConn := s.findLocked(self)
	// 接続は登録順に追加される。同一端末の最新の接続からたどって列を並べる。
	for i := len(s.connections) - 1; i >= 0; i-- {
		c := s.connections[i]
		if _, ok := indices[c.key]; !ok {
			indices[c.key] = len(r.Devices)
			r.Devices = append(r.Devices, Endpoint{ID: publicID(c.key), Name: c.name, Priorities: map[Feature]int{}, Self: selfConn != nil && selfConn.key == c.key})
		}
	}
	for _, f := range features {
		ranked := []*connection{}
		for _, c := range s.connections {
			if c.enabled[f] && s.resolveLocked(f, c.key) == c {
				ranked = append(ranked, c)
			}
		}
		sort.Slice(ranked, func(i, j int) bool { return ranked[i].order > ranked[j].order })
		for i, c := range ranked {
			r.Devices[indices[c.key]].Priorities[f] = i + 1
		}
		route := Route{Selected: publicID(s.selected[f])}
		if c := s.resolveLocked(f, s.selected[f]); c != nil {
			route.Active = publicID(c.key)
		}
		r.Features[f] = route
	}
	return r
}
func (s *Store) Subscribe() (<-chan struct{}, func()) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.subscribers == nil {
		s.subscribers = map[chan struct{}]struct{}{}
	}
	changed := make(chan struct{}, 1)
	s.subscribers[changed] = struct{}{}
	return changed, func() { s.mu.Lock(); defer s.mu.Unlock(); delete(s.subscribers, changed) }
}
func (s *Store) notifyLocked() {
	// 手動選択中の機能が利用不能になったら自動へ戻す。再接続で手動に戻さない。
	for f, key := range s.selected {
		if key != "" && s.resolveLocked(f, key) == nil {
			delete(s.selected, f)
		}
	}
	voice := ""
	if c := s.resolveLocked(Voice, s.selected[Voice]); c != nil {
		voice = c.id
	}
	if voice != s.activeID {
		s.activeID = voice
		s.activeRevision++
	}
	for changed := range s.subscribers {
		select {
		case changed <- struct{}{}:
		default:
		}
	}
}

// 公開する選択IDと、同一プロファイルを識別するランダムなキーは分ける。
// 選択画面から他端末のキーを取得し、その端末として登録することはできない。
func publicID(key string) string {
	if key == "" {
		return ""
	}
	return fmt.Sprintf("%x", sha256.Sum256([]byte(key)))
}
func NameFromUserAgent(userAgent string) string {
	for _, name := range []string{"iPhone", "iPad", "Android", "Mac", "Windows", "Linux"} {
		if strings.Contains(userAgent, name) {
			return name
		}
	}
	return "端末"
}
