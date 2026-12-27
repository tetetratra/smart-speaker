package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/tetetratra/smart-speaker/internal/components/brain"
	"github.com/tetetratra/smart-speaker/internal/components/conversationflow"
	"github.com/tetetratra/smart-speaker/internal/components/conversationrecorder"
	"github.com/tetetratra/smart-speaker/internal/features/display"
	"github.com/tetetratra/smart-speaker/internal/features/generation"
	"github.com/tetetratra/smart-speaker/internal/features/playbackpause"
	"github.com/tetetratra/smart-speaker/internal/graph"
	"github.com/tetetratra/smart-speaker/internal/states/conversationhistory"
	"github.com/tetetratra/smart-speaker/internal/tools/execution"
	"github.com/tetetratra/smart-speaker/internal/types"
)

// #595: 読み上げの確認と無音待ちを、実際の会話進行・頭脳AI REST経路へ流す。
// 連続した音読、新しい発話、端末切替後も、通常の返答では追い発話を呼ばない。
func TestSilenceFollowupLifecycleThroughBrainGraph(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		history, err := conversationhistory.NewStore(filepath.Join(t.TempDir(), "history.json"))
		if err != nil {
			t.Fatal(err)
		}
		displays := display.NewStore()
		displays.Join("first", "speaker")
		displays.Join("second", "phone")
		if err = displays.Select("speaker"); err != nil {
			t.Fatal(err)
		}
		gen := generation.NewStore()
		flow, err := conversationflow.NewStage(conversationflow.Config{Generation: gen, Display: displays, Pause: playbackpause.NewStore()})
		if err != nil {
			t.Fatal(err)
		}
		var mu sync.Mutex
		var requests []string
		answers := []struct {
			text   string
			follow bool
		}{
			{"音読の前半", true},
			{"音読の後半", true},
			{"通常の回答", false},
			{"別の音読", true},
			{"切替後の通常回答", false},
		}
		client := &http.Client{Transport: retentionTransport(func(r *http.Request) (*http.Response, error) {
			raw, err := io.ReadAll(r.Body)
			if err != nil {
				return nil, err
			}
			mu.Lock()
			i := len(requests)
			requests = append(requests, string(raw))
			mu.Unlock()
			if i >= len(answers) {
				return nil, fmt.Errorf("不要な頭脳AI呼び出し")
			}
			out, _ := json.Marshal(map[string]any{"recipient": nil, "text": answers[i].text, "follow_up_on_silence": answers[i].follow})
			response, _ := json.Marshal(map[string]any{"id": fmt.Sprint(i), "output": []any{map[string]any{"type": "message", "content": []any{map[string]string{"type": "output_text", "text": string(out)}}}}})
			return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(string(response)))}, nil
		})}
		brainNode, err := brain.NewStage(brain.Config{APIKey: "fixture", Endpoint: "http://fixture/brain", Model: "fixture", Client: client, Generation: gen, History: history, Executor: execution.New(nil)})
		if err != nil {
			t.Fatal(err)
		}
		// 入力と再生完了は検証用のイベントで渡す。会話の流れとAI HTTP呼び出しは本体のもの。
		eventSource := func() *graph.Stage {
			node := &graph.Stage{Downstream: make(chan types.Event), Upstream: make(chan types.Event)}
			node.Run = func(ctx context.Context) {
				defer close(node.Downstream)
				for {
					if _, ok := node.Receive(ctx); !ok {
						return
					}
				}
			}
			return node
		}
		input, chat := eventSource(), eventSource()
		var replies []types.EventResponseRequest
		output := &graph.Stage{Upstream: make(chan types.Event), Downstream: make(chan types.Event)}
		output.Run = func(ctx context.Context) {
			defer close(output.Downstream)
			for {
				e, ok := output.Receive(ctx)
				if !ok {
					return
				}
				if req, ok := e.(types.EventResponseRequest); ok {
					mu.Lock()
					replies = append(replies, req)
					mu.Unlock()
				}
			}
		}
		g := graph.New()
		wireGraph(g, appStages{input: input, chat: chat, recorder: conversationrecorder.NewStage(conversationrecorder.Config{History: history}), flow: flow, brain: brainNode, response: output})
		done := make(chan error, 1)
		go func() { done <- g.Run(ctx) }()
		defer func() { cancel(); <-done; _ = g.Close() }()
		voice := func(id, text string) types.EventPlaybackAcknowledged {
			t.Helper()
			input.Downstream <- types.EventVoiceDecision{GenerationID: gen.Current(), Context: ctx, DelegateToBrain: true, Record: types.ConversationInput{ID: id, Role: types.RoleUser, Source: types.RealtimeSource, CreatedAt: time.Now(), Record: types.ConversationRecord{Text: text}, ConversationFlags: types.ConversationFlags{ModelAlreadyKnows: true, RealtimeContext: true}}}
			synctest.Wait()
			mu.Lock()
			defer mu.Unlock()
			if len(replies) == 0 {
				t.Fatal("応答が届きません")
			}
			got := replies[len(replies)-1]
			peer, rev := displays.ActiveSelection()
			return types.EventPlaybackAcknowledged{ReplyID: got.PlaybackReplyID, PeerID: peer, SelectionRevision: rev, GenerationID: got.GenerationID}
		}
		ack := func(a types.EventPlaybackAcknowledged) { chat.Downstream <- a; synctest.Wait() }
		advance := func(d time.Duration, n int) {
			t.Helper()
			time.Sleep(d)
			synctest.Wait()
			mu.Lock()
			defer mu.Unlock()
			if len(requests) != n || len(replies) != n {
				t.Fatalf("頭脳AI=%d 応答=%d want=%d", len(requests), len(replies), n)
			}
		}
		first := voice("first-request", "最初の音読")
		if first.ReplyID == "" {
			t.Fatal("音読に再生確認IDを付けていない")
		}
		// 生成完了時点や別端末の確認では5秒を数えない。
		wrong := first
		wrong.PeerID = "second"
		ack(wrong)
		advance(time.Hour, 1)
		ack(first)
		advance(4*time.Second, 1)
		ack(first) // 再送で期限を延ばさない
		advance(time.Second, 2)
		mu.Lock()
		followups := slices.Clone(requests)
		replySnapshot := slices.Clone(replies)
		mu.Unlock()
		if !strings.Contains(followups[1], "5秒間返事がありません") || !strings.Contains(followups[1], "音読の前半") {
			t.Fatal("再生確認に対応した依頼を頭脳AIへ渡していない")
		}
		peer, rev := displays.ActiveSelection()
		second := types.EventPlaybackAcknowledged{ReplyID: replySnapshot[1].PlaybackReplyID, PeerID: peer, SelectionRevision: rev, GenerationID: replySnapshot[1].GenerationID}
		if second.ReplyID == "" {
			t.Fatal("続きの再生確認IDがありません")
		}
		ack(second)
		advance(4*time.Second, 2)
		input.Downstream <- types.EventSpeechStart{} // 無音期限直前に次の発話
		synctest.Wait()
		normal := voice("normal-request", "普通の質問")
		if normal.ReplyID != "" {
			t.Fatal("追い発話不要の回答に再生確認IDを付けた")
		}
		ack(second) // 古い確認が再送されても新しい回答を変えない
		ack(normal)
		advance(time.Hour, 3)
		third := voice("other-reading", "別の音読をして")
		ack(third)
		advance(4*time.Second, 4)
		if err = displays.Select("phone"); err != nil {
			t.Fatal(err)
		}
		advance(time.Second, 4)
		ack(third)
		end := voice("new-phone", "切替後の質問")
		if end.ReplyID != "" {
			t.Fatal("通常の回答に追い発話を求めた")
		}
		advance(time.Hour, 5)
		var brainRecords int
		for _, row := range history.Snapshot() {
			if row.Source == types.BrainSource && row.Role == types.RoleAgentReply {
				brainRecords++
			}
		}
		if brainRecords != 5 {
			t.Fatal("応答の記録が重複した", brainRecords)
		}
	})
}
