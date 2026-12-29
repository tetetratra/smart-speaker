package whiteboard

import (
	"encoding/json"
	"strings"

	"github.com/tetetratra/smart-speaker/internal/features/screenupdates"
	"github.com/tetetratra/smart-speaker/internal/states/conversationhistory"
	"github.com/tetetratra/smart-speaker/internal/types"
)

// Target は同じブロック形式を使う独立した表示先を表す。
type Target struct {
	stateType string
	label     string
	guidance  string
}

var (
	WhiteboardTarget = Target{"whiteboard", "ホワイトボード", "会話中の説明や相談結果を画面で補うための表示領域です。文章・表・図・数式などを画面で見せると理解しやすくなる場合は、ユーザーから表示を明示的に頼まれていなくても積極的に活用してください。毎回の会話で更新する必要はありません。"}
	WidgetTarget     = Target{"widget", "ウィジェット", "天気・予定・ニュースなど、会話が変わっても表示しておきたい情報を上部の固定枠に表示します。原則として現在の内容を維持してください。定期実行の指示に従って更新する場合か、ユーザーがウィジェットの内容の更新を明示的に頼んだ場合だけ呼び出してください。通常の会話や相談の回答のためには更新せず、ホワイトボードを使ってください。"}
)

// View は会話履歴から最新の表示内容を取り出す。独立した保存ファイルは持たない。
type View struct {
	target  Target
	history *conversationhistory.Store
}

func NewView(history *conversationhistory.Store, target Target) *View {
	return &View{target: target, history: history}
}

// 記録された成功時の引数を、ツール実行時と同じ検証・正規化で復元する。
func (v *View) recordedBlocks(record types.ConversationInput) ([]block, bool) {
	name := "set_" + v.target.stateType
	if record.Role != types.RoleTool || record.Source != name || record.Error != "" {
		return nil, false
	}
	text, ok := strings.CutPrefix(record.TextRecord().Text, name+": ")
	if !ok {
		return nil, false
	}
	args, ok := strings.CutSuffix(text, " → {}")
	if !ok {
		return nil, false
	}
	var input map[string]any
	if json.Unmarshal([]byte(args), &input) != nil {
		return nil, false
	}
	blocks, err := boardBlocks(input)
	return blocks, err == nil
}

// 最新の成功記録はメモリ化済みでも原本に残る。空配列による消去も最新値として扱う。
func (v *View) blocks() json.RawMessage {
	raw := json.RawMessage("[]")
	_ = v.history.WalkOriginals(func(record types.ConversationInput) bool {
		blocks, ok := v.recordedBlocks(record)
		if !ok {
			return true
		}
		raw, _ = json.Marshal(blocks)
		return false
	})
	return raw
}

// ScreenSetting は会話履歴に記録が足されたとき、既存の画面状態配信で最新値を送る。
func (v *View) ScreenSetting() screenupdates.Setting {
	return screenupdates.Setting{
		StateType: v.target.stateType,
		Subscribe: func() (<-chan struct{}, func()) {
			return v.history.Subscribe(func(record types.ConversationInput) bool { _, ok := v.recordedBlocks(record); return ok })
		},
		Snapshot: func() map[string]any { return map[string]any{"blocks": v.blocks()} },
	}
}
