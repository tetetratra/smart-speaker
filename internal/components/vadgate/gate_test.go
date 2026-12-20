package vadgate

import (
	"bytes"
	"math"
	"testing"
	"time"
)

type sampleDetector struct {
	hits  map[int]float32
	calls int
}

func (d *sampleDetector) Process(_ []float32) float32 {
	d.calls++
	return d.hits[d.calls]
}
func (d *sampleDetector) Reset() {}

func TestPreRollAndContinuousAudio(t *testing.T) {
	now := time.Unix(120, 0)
	model := &sampleDetector{hits: map[int]float32{1: .5, 164: .5, 165: .8}}
	g := &Gate{detector: model, data: make([]byte, pcmBytesPerSecond*5)}
	const chunk = 1536 // PCM 32ms / 模型入力512サンプル
	var all []byte
	for i := 1; i <= 165; i++ {
		input := bytes.Repeat([]byte{byte(i), byte(i >> 8)}, chunk/2)
		all = append(all, input...)
		got := g.Input(input, now, 3*time.Minute)
		if i < 165 {
			if got != nil || !g.Waiting() {
				t.Fatalf("単発の検知または待機音を送信しました: %d", i)
			}
			continue
		}
		if !bytes.Equal(got, all[len(all)-pcmBytesPerSecond*5:]) || g.Waiting() {
			t.Fatal("リングの先頭・末尾・順序または開閉状態が不正です")
		}
	}
	live := []byte{1, 2, 3, 4}
	if !bytes.Equal(g.Input(live, now, 3*time.Minute), live) || model.calls != 165 {
		t.Fatal("会話中に再判定したか、ライブ音声をそのまま送っていません")
	}
	g.Reset()
	if !g.Waiting() || g.used != 0 || g.sampleCount != 0 || g.n != 0 {
		t.Fatal("端末／接続切替で旧データが残りました")
	}
}

func TestWindowInitialRefreshAndTailBound(t *testing.T) {
	start := time.Unix(120, 0)
	window := 3 * time.Minute
	model := &sampleDetector{hits: map[int]float32{1: .9, 2: .8}}
	g := &Gate{detector: model, data: make([]byte, pcmBytesPerSecond*5)}
	g.Extend(start, window)
	if !g.Waiting() {
		t.Fatal("発話を検知していないのに開きました")
	}
	g.Input(make([]byte, 3072), start, window)
	if g.Waiting() || g.Expire(start.Add(window-time.Nanosecond), false, true) {
		t.Fatal("検知だけで初回の3分を開いていません")
	}
	g.Extend(start.Add(time.Minute), window)
	if g.Expire(start.Add(window), false, true) {
		t.Fatal("既存の会話の合図で時間が延びていません")
	}
	end := start.Add(window + time.Minute)
	if g.Expire(end, false, true) || g.Expire(end.Add(startGrace-time.Nanosecond), false, true) {
		t.Fatal("期限ぎりぎりの発話開始を受け取る前に切断しました")
	}
	// 受け取り猶予中に後段が発話開始を返した後は、終了の判定を待つ。
	if g.Expire(end.Add(startGrace), true, true) || g.Expire(end.Add(maxDrain-time.Nanosecond), true, true) {
		t.Fatal("確定しないうちに語尾を切りました")
	}
	if !g.Expire(end.Add(maxDrain), true, true) || !g.Waiting() {
		t.Fatal("確定が届かない場合の猶予に上限がありません")
	}
}

func TestInvalidModelScoreDoesNotOpenGate(t *testing.T) {
	g := &Gate{
		detector: &sampleDetector{hits: map[int]float32{1: .9, 2: float32(math.NaN()), 3: 4, 4: .8, 5: .9}},
		data:     make([]byte, pcmBytesPerSecond*5),
	}
	frame := make([]byte, 1536)
	now := time.Unix(120, 0)
	if out := g.Input(bytes.Repeat(frame, 4), now, 3*time.Minute); len(out) != 0 || !g.Waiting() || !g.invalidScoreReported {
		t.Fatal("異常な判定値は転送せず、異常を記録する必要があります")
	}
	if out := g.Input(frame, now, 3*time.Minute); len(out) != 5*len(frame) || g.Waiting() {
		t.Fatal("その後に有効な発話判定が続いた場合は転送します")
	}
}
