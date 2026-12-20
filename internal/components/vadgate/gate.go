// Package vadgate は、Realtime が発話の区切りを判断する前に、待機中の音声を送るか決める。
package vadgate

import (
	"encoding/binary"
	"log"
	"time"

	"github.com/zserge/govad"
)

const (
	// 入力は既存の Realtime と同じ24kHz、16ビット、モノラルPCM。
	pcmBytesPerSecond = 24000 * 2
	preRoll           = 5 * time.Second
	speechThreshold   = 0.35
	// 前置雑音で単発の高い値が出ても待機を解除しない。
	speechFrames = 2
	// 会話の期限が来ても、すでに送った発話が区切られるまでは送信を続ける。
	maxDrain = 15 * time.Second
	// 期限の直前に送った音声の発話開始通知を受け取る短い猶予。
	startGrace = time.Second
)

type detector interface {
	Process([]float32) float32
	Reset()
}

// Gate は単一の音声ストリーム専用。送信中は判定器を呼ばない。
type Gate struct {
	detector             detector
	data                 []byte
	next, used           int
	model                [govad.SamplesPerFrame]float32
	n                    int
	samples              [3]int16
	sampleCount          int
	hits                 int
	until                time.Time
	invalidScoreReported bool
}

func New() (*Gate, error) {
	model, err := govad.New()
	if err != nil {
		return nil, err
	}
	return &Gate{detector: model, data: make([]byte, pcmBytesPerSecond*int(preRoll/time.Second))}, nil
}

func (g *Gate) Waiting() bool { return g.until.IsZero() }

// Reset は端末や接続が替わるとき、前の音声と判定状態を再利用しないようにする。
func (g *Gate) Reset() {
	clear(g.data)
	g.next, g.used, g.n, g.sampleCount = 0, 0, 0, 0
	g.detector.Reset()
	g.hits = 0
	g.until = time.Time{}
}

// Input は待機中の音声をリングに入れ、最初の検知でまだ送っていない音を古い順に返す。
func (g *Gate) Input(pcm []byte, now time.Time, timeout time.Duration) []byte {
	if !g.Waiting() {
		return pcm
	}
	for _, b := range pcm {
		g.data[g.next] = b
		g.next = (g.next + 1) % len(g.data)
		if g.used < len(g.data) {
			g.used++
		}
	}
	for i := 0; i+1 < len(pcm); i += 2 {
		g.samples[g.sampleCount] = int16(binary.LittleEndian.Uint16(pcm[i:]))
		g.sampleCount++
		if g.sampleCount != 3 {
			continue
		}
		g.sampleCount = 0
		// 24kHzの3サンプルの重なりを平均して、判定用の16kHzを2サンプル作る。
		a, b, c := float32(g.samples[0]), float32(g.samples[1]), float32(g.samples[2])
		g.model[g.n], g.model[g.n+1] = (2*a+b)/(3*32768), (b+2*c)/(3*32768)
		g.n += 2
		if g.n != len(g.model) {
			continue
		}
		g.n = 0
		score := g.detector.Process(g.model[:])
		// 異常な判定値を発話扱いにしない。各フレームで同じエラーを繰り返さない。
		if !(score >= 0 && score <= 1) {
			if !g.invalidScoreReported {
				log.Printf("ローカルVAD: 判定値が範囲外: %v", score)
				g.invalidScoreReported = true
			}
			g.hits = 0
			continue
		}
		if score < speechThreshold {
			g.hits = 0
			continue
		}
		g.hits++
		if g.hits < speechFrames {
			continue
		}
		start := (g.next + len(g.data) - g.used) % len(g.data)
		count := min(g.used, len(g.data)-start)
		out := make([]byte, g.used)
		copy(out, g.data[start:start+count])
		copy(out[count:], g.data[:g.used-count])
		g.Reset()
		g.until = now.Add(timeout)
		return out
	}
	return nil
}

// Extend は既存の会話の合図だけを使う。音を通すだけでは期限を延ばさない。
func (g *Gate) Extend(now time.Time, timeout time.Duration) {
	if !g.Waiting() {
		g.until = maxTime(g.until, now.Add(timeout))
	}
}

func maxTime(a, b time.Time) time.Time {
	if a.Before(b) {
		return b
	}
	return a
}

// Expire は期限を過ぎた窓を閉じる。発話区切りを待てるのは短い猶予の間だけ。
func (g *Gate) Expire(now time.Time, busy, connected bool) bool {
	if g.Waiting() || now.Before(g.until) || (connected && now.Before(g.until.Add(startGrace))) || (busy && now.Before(g.until.Add(maxDrain))) {
		return false
	}
	g.Reset()
	return true
}
