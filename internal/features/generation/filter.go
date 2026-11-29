package generation

import (
	"context"

	"github.com/tetetratra/smart-speaker/internal/eventqueue"
	"github.com/tetetratra/smart-speaker/internal/graph"
	"github.com/tetetratra/smart-speaker/internal/types"
)

// AttachFilter は対象ステージへ、投入時と受信直後の世代判定を注入する。
// キュー内は到着した最新世代だけを残し、受け渡し待ちで変わった世代は処理開始前に再確認する。
// グラフの起動前に、対象ステージごとに呼び出す。
func AttachFilter(stage *graph.Stage, store *Store) {
	stage.EnqueueHook = latestOnly()
	stage.ReceiveFilters = append(stage.ReceiveFilters, func(_ context.Context, e types.Event) bool {
		id, ok := outputGeneration(e)
		return !ok || store.IsCurrent(id)
	})
}

// latestOnly はキューごとの最新世代を保持する。呼び出しはキューのロック内で直列化される。
func latestOnly() eventqueue.EnqueueHook[types.Event] {
	var latest types.GenerationID
	return func(items []types.Event, e types.Event) ([]types.Event, bool) {
		if id, ok := outputGeneration(e); ok {
			if id < latest {
				return items, false
			}
			if id > latest {
				latest = id
				kept := items[:0]
				for _, old := range items {
					if oldID, has := outputGeneration(old); !has || oldID >= id {
						kept = append(kept, old)
					}
				}
				// 除去したイベントへの参照を残さない。
				for i := len(kept); i < len(items); i++ {
					items[i] = nil
				}
				items = kept
			}
		}
		return items, true
	}
}

// outputGeneration は応答出力の世代だけを取り出す。履歴・ツール結果は破棄対象にしない。
func outputGeneration(e types.Event) (types.GenerationID, bool) {
	switch p := e.(type) {
	case types.EventResponseText:
		return p.GenerationID, true
	case types.EventTimelineItem:
		return p.GenerationID, true
	case types.EventPlayableSpeech:
		return p.GenerationID, true
	case types.EventAudioFrame:
		return p.GenerationID, true
	case types.EventAudioSent:
		return p.GenerationID, true
	case types.EventAgentTimelineEnd:
		return p.GenerationID, true
	default:
		return 0, false
	}
}
