// Package display は、接続中の端末の一覧と、会話の音声（マイク入力と読み上げ）を受け持つ端末を管理する。
// 受け持つ端末は常に1台で、設定画面と AI のツールから選ぶ。選択はメモリだけに持ち、再起動で消える。
package display

import (
	"fmt"
	"strings"
	"sync"
)

// Device は接続中の端末。ConnID は /ws/chat の接続の ID で、WebRTC の PeerID と同じ値。
type Device struct {
	ConnID string
	Name   string
	// Active は、この端末が会話の音声を受け持っているか。
	Active bool
}

type Store struct {
	mu sync.Mutex
	// devices は接続順に並べる。最後の要素が、最後に接続した端末。
	devices []Device
	// selected は選ばれた端末の名前。その名前の端末が接続していない間も残し、接続したらその端末に戻す。
	selected       string
	activeID       string
	activeRevision uint64
	subscribers    map[chan struct{}]struct{}
}

func NewStore() *Store { return &Store{} }

// Join は接続した端末を加える。
func (s *Store) Join(connID, name string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.devices = append(s.devices, Device{ConnID: connID})
	s.claimLocked(len(s.devices)-1, name)
	s.notifyLocked()
}

// Leave は切断した端末を外す。選択は残す。
func (s *Store) Leave(connID string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if i := s.indexLocked(connID); i >= 0 {
		s.devices = append(s.devices[:i], s.devices[i+1:]...)
		s.notifyLocked()
	}
}

// Rename は端末の名前を替える。選ばれていた端末なら、選択も新しい名前に付け替える。
func (s *Store) Rename(connID, name string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	i := s.indexLocked(connID)
	if i < 0 {
		return
	}
	if s.devices[i].Name == s.selected {
		s.selected = name
	}
	s.claimLocked(i, name)
	s.notifyLocked()
}

// Select は、会話の音声を受け持つ端末を名前で選ぶ。接続中の端末の名前でなければエラーを返す。
func (s *Store) Select(name string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.indexByNameLocked(name) < 0 {
		names := make([]string, 0, len(s.devices))
		for _, d := range s.devices {
			names = append(names, d.Name)
		}
		return fmt.Errorf("接続中の端末に「%s」はありません。接続中の端末: %s", name, strings.Join(names, "、"))
	}
	s.selected = name
	s.notifyLocked()
	return nil
}

// Active は、会話の音声を受け持つ端末の ConnID を返す。
// 選ばれた端末が接続していればその端末、していなければ最後に接続した端末。誰もいなければ空。
func (s *Store) Active() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.activeLocked()
}

// ActiveSelection は、音声の受け持ちが替わった回数と現在の接続IDをまとめて返す。
// いったん別の端末になってから戻った場合も、切替前の音声の確認は再利用しない。
func (s *Store) ActiveSelection() (string, uint64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.activeID, s.activeRevision
}

// Snapshot は接続中の端末を接続順に返す。
func (s *Store) Snapshot() []Device {
	s.mu.Lock()
	defer s.mu.Unlock()
	active := s.activeLocked()
	out := make([]Device, len(s.devices))
	for i, d := range s.devices {
		d.Active = d.ConnID == active
		out[i] = d
	}
	return out
}

// Subscribe は一覧と選択の変更を通知する。通知が重なった場合はまとめ、受信側で Snapshot を読み直す。
func (s *Store) Subscribe() (<-chan struct{}, func()) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.subscribers == nil {
		s.subscribers = make(map[chan struct{}]struct{})
	}
	changed := make(chan struct{}, 1)
	s.subscribers[changed] = struct{}{}
	return changed, func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		delete(s.subscribers, changed)
	}
}

func (s *Store) activeLocked() string {
	if i := s.indexByNameLocked(s.selected); i >= 0 {
		return s.devices[i].ConnID
	}
	if len(s.devices) == 0 {
		return ""
	}
	return s.devices[len(s.devices)-1].ConnID
}

// claimLocked は i 番目の端末に name を付ける。ほかの端末が同じ名前なら、その端末に番号を付け直す。
// 後から名乗った接続に元の名前を渡すのは、切断に気づけていない古い接続が残っていても、選択を新しい接続に付けるため。
func (s *Store) claimLocked(i int, name string) {
	s.devices[i].Name = name
	for j := range s.devices {
		if j != i && s.devices[j].Name == name {
			s.devices[j].Name = s.freeNameLocked(name)
		}
	}
}

// freeNameLocked は「name (2)」「name (3)」…のうち、まだ使われていない最初の名前を返す。
func (s *Store) freeNameLocked(name string) string {
	for n := 2; ; n++ {
		candidate := fmt.Sprintf("%s (%d)", name, n)
		if s.indexByNameLocked(candidate) < 0 {
			return candidate
		}
	}
}

func (s *Store) indexLocked(connID string) int {
	for i, d := range s.devices {
		if d.ConnID == connID {
			return i
		}
	}
	return -1
}

func (s *Store) indexByNameLocked(name string) int {
	if name == "" {
		return -1
	}
	for i, d := range s.devices {
		if d.Name == name {
			return i
		}
	}
	return -1
}

func (s *Store) notifyLocked() {
	if current := s.activeLocked(); current != s.activeID {
		s.activeID = current
		s.activeRevision++
	}
	for changed := range s.subscribers {
		select {
		case changed <- struct{}{}:
		default:
		}
	}
}

// NameFromUserAgent は、名前を登録していない端末の名前を User-Agent から作る。
// iPhone 同士のように同じ名前になる端末は、Store が番号を付けて見分ける。
func NameFromUserAgent(userAgent string) string {
	for _, name := range []string{"iPhone", "iPad", "Android", "Mac", "Windows", "Linux"} {
		if strings.Contains(userAgent, name) {
			return name
		}
	}
	return "端末"
}
