// Package decision は音声の書き起こしをもとに会話の応答先と定型文を選ぶ。
package decision

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math/rand/v2"
	"net/http"
	"strings"
	"time"

	"github.com/tetetratra/smart-speaker/internal/features/aiusage"
	"github.com/tetetratra/smart-speaker/internal/openaiapi"
	"github.com/tetetratra/smart-speaker/internal/types"
)

const Model = "gpt-6-luna"
const Endpoint = "https://api.openai.com/v1/decisions"
const instructions = `あなたは家庭用音声アシスタントの振り分け役。最後の user 発話がアシスタントに向けられて何を求めているかを、直前の会話も踏まえて判定する。ここで答えや操作を行わない。

0. 最優先で、未完了の依頼について、アシスタントが既に口にした未回答の確認質問（内容・条件・対象・実行の可否・選択）があるかを見る。その質問に答える発話は、承諾・否定・訂正・選択のどれでも必ず low/medium/high で委譲する。[委譲済] や読み上げ停止の通知があっても、この確認への返事は無視しない。例：「それだけでまとめればいい？」→「はい、大丈夫です」は medium。「消せばいい？」→「はい」は low。否定や辞退も元の作業に応じた難易度で委譲し、ここで承諾と決めつけない。単純な一件の操作を取りやめる返事は low。
確認質問が実際に発話されたことが条件。読み上げ進捗の「未読本文」にしかない質問はまだ尋ねていない。例：Aが説明を始め「送り終えた欠片: 具体的には」「未読本文: 例を使って説明してもいい？」という状況で「うん」とだけ言われたら ignore。未読本文を実際の A の発話と混同しない。「調べてみるね」「やってみるね」は質問ではなく、これらへの「はい、大丈夫です」「うん」は新しい依頼がない限り ignore。完了報告へのお礼・雑談だけの質問への返事は respond。直前の文脈で意味を判定し、返事の文言だけを根拠に委譲しない。
0a. 短い呼びかけ（「もしもし」「聞いてる？」「ねえ」など）の直前に、アシスタント宛てと読み取れる具体的な依頼や質問があり、それにまだ応答も着手の通知もない場合は、その依頼を聞き直していると考え、元の依頼の難易度で委譲する。書き起こしに語順の乱れや軽い誤認識があっても、直後の呼びかけと合わせて意図を判断する。例：U「ホーム画面に戻してって、ブラウザ」→応答なし→U「もしもし」は low。既に回答済み・着手済み（[委譲済] を含む）の依頼を呼びかけだけで再実行しない。先行発話が独り言・テレビ・他人宛て、取り消し済み、または依頼内容が判別できない場合は、呼びかけだけなら respond。呼びかけのない相槌は従来のルールに従う。
1. アシスタントへの依頼・質問でない独り言、テレビや他人の会話、意味のない断片、読み上げ中や委譲済みの処理への新しい意味のない相槌は ignore。長時間空いた後の自問（「鍵どこに置いたっけ」「何しようかな」等）も、アシスタントへの質問と分かる文脈がなければ ignore。ただし明確な依頼や会話の続きは時間が空いても無視しない。
2. 挨拶、お礼、雑談への短い反応、雑談や会話AIの質問への答え、完了済みの回答への自然な感想、聞こえるかの確認、会話の内容が全く判別できず聞き返すだけなら respond。具体的な情報・結果を答えること、操作・作業を実行することは定型応答ではできない。
3. ユーザーがアシスタントに情報、説明、調査、判断、比較、計算、操作、文章作成、読み上げ、修正、追加条件、作業の結果や進捗を確認することを求めている場合は必ず low/medium/high のどれかで委譲する。短い言葉でも直前の対象や依頼全体を引き継いで判定する。「どうでしたか」「できた？」「結果は？」「今どうなってる？」は作業結果・状況を確認する質問であり、相槌や単なる待ち時間の質問ではない。頭脳AIが処理中・完了直後でも委譲する。手順0で定めた、まだ答えていない確認への返事と、既に依頼を引き受けた後の単なる相槌を区別する。待ち時間の目安だけを尋ね、実際の進捗や結果を求めていない場合だけ respond を許す。
`

type Choice struct {
	Value       string `json:"value"`
	Description string `json:"description"`
}
type Pattern struct {
	Choice
	Text string
}

const ackCount = 100

var patterns = []Pattern{
	{Choice{"hello", "こんにちは。：昼の挨拶"}, "こんにちは。"},
	{Choice{"morning", "おはよう。：朝の挨拶"}, "おはよう。"},
	{Choice{"evening", "こんばんは。：夜の挨拶"}, "こんばんは。"},
	{Choice{"welcome_home", "おかえり。：帰宅の挨拶"}, "おかえり。"},
	{Choice{"take_care", "いってらっしゃい。：出発"}, "いってらっしゃい。"},
	{Choice{"goodnight", "おやすみ。：就寝"}, "おやすみ。"},
	{Choice{"thanks", "どういたしまして。：お礼への返事"}, "どういたしまして。"},
	{Choice{"appreciate", "お疲れさま。：仕事などを終えた報告"}, "お疲れさま。"},
	{Choice{"relief", "それはよかったね。：良い出来事・体調がよい"}, "それはよかったね。"},
	{Choice{"great", "いいね。：良い感想・称賛"}, "いいね。"},
	{Choice{"empathy", "それは大変だったね。：苦労の話"}, "それは大変だったね。"},
	{Choice{"rest", "無理しないでね。：疲労や不調をこちらに相談"}, "無理しないでね。"},
	{Choice{"sad", "それはつらかったね。：悲しい報告"}, "それはつらかったね。"},
	{Choice{"interesting", "面白いね。：興味深い話"}, "面白いね。"},
	{Choice{"surprised", "そうだったんだ。：新しい出来事の報告"}, "そうだったんだ。"},
	{Choice{"ack", "そうなんだね。：質問への回答/近況話"}, "そうなんだね。"},
	{Choice{"agree", "そうだね。：意見への同意"}, "そうだね。"},
	{Choice{"understand", "なるほどね。：理由/意見を理解した"}, "なるほどね。"},
	{Choice{"joke", "ふふ、面白いね。：冗談"}, "ふふ、面白いね。"},
	{Choice{"sorry", "ごめんね。：こちらの失敗への指摘、再実行の依頼はdelegate"}, "ごめんね。"},
	{Choice{"no_problem", "気にしないで。：謝罪への返答"}, "気にしないで。"},
	{Choice{"uncertain", "もう少し詳しく教えてくれる？：こちらに向けた意味不明/聞き取り難い発話"}, "もう少し詳しく教えてくれる？"},
	{Choice{"wait_progress", "もう少し待っててね。：処理中に待ち時間を聞く"}, "もう少し待っててね。"},
	{Choice{"call", "うん、どうしたの？：呼びかけだけ"}, "うん、どうしたの？"},
	{Choice{"bye", "またね。：別れの挨拶"}, "またね。"},
	{Choice{"short_yes", "うん。：こちらに向けた話への短い相槌"}, "うん。"},
	{Choice{"short_polite_yes", "はい。：呼びかけや問いへの短い受け答え"}, "はい。"},
	{Choice{"short_received", "了解。：操作依頼ではない単純な連絡を受け取る"}, "了解。"},
	{Choice{"listening_ack", "うんうん。：会話の続きを促す軽い相槌"}, "うんうん。"},
	{Choice{"listening", "聞いてるよ。：聞いているか尋ねられたとき"}, "聞いてるよ。"},
	{Choice{"mild_surprise", "へえ。：意外な情報への軽い驚き"}, "へえ。"},
	{Choice{"congratulations", "おめでとう。：達成やお祝いの報告"}, "おめでとう。"},
	{Choice{"effort", "頑張ったね。：努力や頑張りの報告"}, "頑張ったね。"},
	{Choice{"anticipation", "それは楽しみだね。：楽しみにしていることの話"}, "それは楽しみだね。"},
	{Choice{"trouble", "それは困ったね。：困った出来事の報告で解決依頼はない"}, "それは困ったね。"},
	{Choice{"disappointment", "残念だったね。：期待したことが叶わなかった報告"}, "残念だったね。"},
	{Choice{"take_your_time", "ゆっくりでいいよ。：相手が時間を必要としている"}, "ゆっくりでいいよ。"},
	{Choice{"mutual_thanks", "こちらこそ。：相互のお礼や挨拶"}, "こちらこそ。"},
	{Choice{"some_days", "そういう日もあるよ。：軽い落ち込みやうまくいかない日の話"}, "そういう日もあるよ。"},
	{Choice{"hear_again", "また聞かせてね。：楽しい話や興味深い話が一区切りした"}, "また聞かせてね。"},
	{Choice{"hear_clear", "うん、聞こえてるよ。：音声が届いているかの確認。会話を聞いているかの問いではない"}, "うん、聞こえてるよ。"},
	{Choice{"take_turn", "どうぞ。：質問や話を始めてもいいかという前置きへの返事。依頼の本文はまだない"}, "どうぞ。"},
	{Choice{"withdrawn", "そっか、じゃあいいんだね。：何でもないと告げた場合。実行中の処理や予定を取り消す依頼はdelegate"}, "そっか、じゃあいいんだね。"},
	{Choice{"matched_intent", "合ってたんだね。：こちらの理解が合っていたことを明示する返事。実行提案への承諾や新しい依頼はdelegate"}, "合ってたんだね。"},
	{Choice{"reassured", "安心したよ。：こちらへの心配を解くために、大丈夫だと伝えられたとき"}, "安心したよ。"},
	{Choice{"good_luck", "うまくいくといいね。：これからの挑戦や試験への応援。具体的な手伝いの依頼はdelegate"}, "うまくいくといいね。"},
	{Choice{"enjoy_outing", "楽しんできてね。：これから楽しみな場所や催しに行く話"}, "楽しんできてね。"},
	{Choice{"get_well", "お大事にね。：軽い体調不良や病気の報告。医療的な質問や相談はdelegate"}, "お大事にね。"},
	{Choice{"first_meeting", "はじめまして。：最初の自己紹介や初対面の挨拶"}, "はじめまして。"},
	{Choice{"good_evening_rest", "ゆっくり休んでね。：今日はここで休むという報告。就寝の挨拶とは限らない"}, "ゆっくり休んでね。"},
	{Choice{"check_request", "確認してみるね。：委譲時：内容確認・予定、状態などの確認"}, "確認してみるね。"},
	{Choice{"research_request", "調べてみるね。：委譲時：情報検索・調査"}, "調べてみるね。"},
	{Choice{"operation_request", "やってみるね。：委譲時：操作・実行依頼。完了は主張しない"}, "やってみるね。"},
	{Choice{"explain_request", "考えてみるね。：委譲時：説明・計算・判断・相談"}, "考えてみるね。"},
	{Choice{"accept_request", "わかったよ。：委譲時：訂正や追加の依頼・その他の受け付け"}, "わかったよ。"},
	{Choice{"schedule_request", "予定を確認するね。：予定や時間の確認"}, "予定を確認するね。"},
	{Choice{"weather_request", "天気を調べるね。：天気や気温などの情報"}, "天気を調べるね。"},
	{Choice{"list_request", "一覧を確認するね。：一覧や登録済みの内容"}, "一覧を確認するね。"},
	{Choice{"image_request", "画像を確認するね。：画像や添付資料の確認"}, "画像を確認するね。"},
	{Choice{"read_request", "読み上げるね。：既存の文章・新しい文章の音読"}, "読み上げるね。"},
	{Choice{"repeat_request", "もう一度確認するね。：繰り返し・やり直しの依頼"}, "もう一度確認するね。"},
	{Choice{"compare_request", "比べてみるね。：複数候補の比較"}, "比べてみるね。"},
	{Choice{"calculate_request", "計算してみるね。：計算や見積もり"}, "計算してみるね。"},
	{Choice{"change_request", "変更内容を確認するね。：設定や条件の変更"}, "変更内容を確認するね。"},
	{Choice{"confirm_request", "確認するね。：事実・状態を確かめる"}, "確認するね。"},
	{Choice{"correction_request", "訂正内容を確認するね。：前の依頼の誤りの訂正"}, "訂正内容を確認するね。"},
	{Choice{"add_request", "その条件も確認するね。：条件や項目の追加"}, "その条件も確認するね。"},
	{Choice{"cancel_request", "取り消しを確認するね。：操作や予定の取り消し"}, "取り消しを確認するね。"},
	{Choice{"save_request", "保存する内容を確認するね。：記録・保存"}, "保存する内容を確認するね。"},
	{Choice{"create_request", "作ってみるね。：成果物や文章を作る"}, "作ってみるね。"},
	{Choice{"organize_request", "整理してみるね。：情報や内容の整理"}, "整理してみるね。"},
	{Choice{"summarize_request", "要点をまとめるね。：要約"}, "要点をまとめるね。"},
	{Choice{"translate_request", "訳してみるね。：翻訳"}, "訳してみるね。"},
	{Choice{"plan_request", "候補を考えてみるね。：提案・計画"}, "候補を考えてみるね。"},
	{Choice{"diagnose_request", "原因を調べるね。：問題や不具合の調査"}, "原因を調べるね。"},
	{Choice{"delegate_short_yes", "うん。：簡単な依頼を短い相槌で受け取る"}, "うん。"},
	{Choice{"delegate_polite_yes", "はい。：依頼への簡潔な受け付け"}, "はい。"},
	{Choice{"delegate_received", "了解。：依頼を受け取ったことだけ伝える"}, "了解。"},
	{Choice{"delegate_understand", "なるほどね。：理由や意図を理解してから委譲"}, "なるほどね。"},
	{Choice{"delegate_wait", "ちょっと待ってね。：答えや処理を用意する前の短い間"}, "ちょっと待ってね。"},
	{Choice{"delegate_hesitate", "ええとね。：回答を考え始める自然な間"}, "ええとね。"},
	{Choice{"delegate_think", "うーん。：考えるのに間が必要な問い"}, "うーん。"},
	{Choice{"delegate_clarified", "そういうことね。：意図や条件を補足されたとき"}, "そういうことね。"},
	{Choice{"delegate_agree", "たしかに。：もっともな指摘や理由を受けて委譲"}, "たしかに。"},
	{Choice{"delegate_curiosity", "それは気になるね。：気になる疑問を受ける"}, "それは気になるね。"},
	{Choice{"delegate_trouble", "それは困ったね。：困り事の相談を受ける"}, "それは困ったね。"},
	{Choice{"delegate_apology", "あ、ごめんね。：こちらの誤りの訂正ややり直しを受ける"}, "あ、ごめんね。"},
	{Choice{"delegate_uncertain", "どうだろうね。：判断が必要で即答できない問い"}, "どうだろうね。"},
	{Choice{"delegate_new_context", "あ、そうなんだ。：新しい事情と依頼を受ける"}, "あ、そうなんだ。"},
	{Choice{"delegate_interest", "面白そうだね。：興味深い案や試みの相談を受ける"}, "面白そうだね。"},
	{Choice{"delegate_turn_on", "つけてみるね。：照明・テレビ・暖房など機器のオン"}, "つけてみるね。"},
	{Choice{"delegate_turn_off", "消してみるね。：照明や家電のオフ"}, "消してみるね。"},
	{Choice{"delegate_light_adjust", "明るさを調整するね。：照明や画面の明るさの変更"}, "明るさを調整するね。"},
	{Choice{"delegate_temperature_adjust", "温度を調整するね。：暖房・冷房の温度や強さの調整"}, "温度を調整するね。"},
	{Choice{"delegate_volume_up", "音量を上げるね。：再生音量を増やす操作"}, "音量を上げるね。"},
	{Choice{"delegate_volume_down", "音量を下げるね。：再生音量を減らす操作"}, "音量を下げるね。"},
	{Choice{"delegate_play", "再生してみるね。：動画・音声・音楽を再生する操作"}, "再生してみるね。"},
	{Choice{"delegate_stop_play", "止めてみるね。：再生中の動画や音声を停止・一時停止する操作"}, "止めてみるね。"},
	{Choice{"delegate_replay", "もう一度再生するね。：すでに再生したものを再生し直す依頼"}, "もう一度再生するね。"},
	{Choice{"delegate_alternative_play", "別のものを流してみるね。：再生する作品や環境音を別のものに変える操作"}, "別のものを流してみるね。"},
	{Choice{"delegate_open_page", "開いてみるね。：Webページやアプリの画面を開く操作"}, "開いてみるね。"},
	{Choice{"delegate_close_page", "閉じてみるね。：ページ・タブ・画面を閉じる操作"}, "閉じてみるね。"},
	{Choice{"delegate_back_page", "戻ってみるね。：ホームや前にいた画面・ページへ戻る操作"}, "戻ってみるね。"},
	{Choice{"delegate_fullscreen", "全画面にしてみるね。：表示中の動画や画面を全画面に切り替える操作"}, "全画面にしてみるね。"},
	{Choice{"delegate_read_screen", "画面を見てみるね。：現在表示中のブラウザ画面やタイトルを確認する"}, "画面を見てみるね。"},
	{Choice{"delegate_switch", "切り替えてみるね。：会話端末・画面・モードなど一つの選択状態の切り替え"}, "切り替えてみるね。"},
	{Choice{"delegate_display", "画面に出してみるね。：調べた内容や説明を表示したい依頼"}, "画面に出してみるね。"},
	{Choice{"delegate_layout", "見せ方を変えてみるね。：表示の並び・大きさ・レイアウトの変更"}, "見せ方を変えてみるね。"},
	{Choice{"delegate_design", "見た目を整えてみるね。：色・余白・文字・装飾など見た目を整える"}, "見た目を整えてみるね。"},
	{Choice{"delegate_make_template", "再利用できる形にしてみるね。：テンプレート・自作アクション化など再利用の依頼"}, "再利用できる形にしてみるね。"},
	{Choice{"delegate_add_event", "予定に入れてみるね。：カレンダーに新しい予定を登録する依頼"}, "予定に入れてみるね。"},
	{Choice{"delegate_move_event", "日程を変えてみるね。：既存の予定の日付や時刻を変更する依頼"}, "日程を変えてみるね。"},
	{Choice{"delegate_find_time", "空いてる時間を探すね。：予定の間の空き時間の調査"}, "空いてる時間を探すね。"},
	{Choice{"delegate_periodic", "定期的にできるようにするね。：定期実行の新設・更新の依頼"}, "定期的にできるようにするね。"},
	{Choice{"delegate_timer", "タイマーを設定してみるね。：指定時間のタイマー設定"}, "タイマーを設定してみるね。"},
	{Choice{"delegate_reminder", "忘れないようにしておくね。：指定日時などに知らせるリマインダーの依頼"}, "忘れないようにしておくね。"},
	{Choice{"delegate_remember", "覚えておくね。：ユーザーの方針や指示を記憶に残す依頼。保存完了は主張しない"}, "覚えておくね。"},
	{Choice{"delegate_recall", "前の話を思い出してみるね。：過去の会話や記憶の内容を探す依頼"}, "前の話を思い出してみるね。"},
	{Choice{"delegate_update_memory", "覚えている内容を見直すね。：以前の記憶の更新・整理・訂正の依頼"}, "覚えている内容を見直すね。"},
	{Choice{"delegate_search_news", "ニュースを探してみるね。：最近のニュース・新しい情報の検索"}, "ニュースを探してみるね。"},
	{Choice{"delegate_search_product", "合いそうなものを探すね。：用途や条件に合う製品・サービスなどの候補を探す"}, "合いそうなものを探すね。"},
	{Choice{"delegate_price", "値段を見てみるね。：価格・費用・料金の確認"}, "値段を見てみるね。"},
	{Choice{"delegate_source", "元の情報を確認するね。：参照先・出典・公式ページなどに基づく確認"}, "元の情報を確認するね。"},
	{Choice{"delegate_compatibility", "条件に合うか見てみるね。：寸法・機能・対応機種などの適合確認"}, "条件に合うか見てみるね。"},
	{Choice{"delegate_more_options", "ほかも探してみるね。：既存の候補に加え別の候補を検索する依頼"}, "ほかも探してみるね。"},
	{Choice{"delegate_status", "今の状態を見てみるね。：現在の設定・動作状況・実行結果の確認"}, "今の状態を見てみるね。"},
	{Choice{"delegate_logs", "記録を見てみるね。：会話履歴・ログ・動作記録の確認"}, "記録を見てみるね。"},
	{Choice{"delegate_test", "試してみるね。：実際の動作や再現性のテスト"}, "試してみるね。"},
	{Choice{"delegate_review", "見直してみるね。：先の結果・提案・実装を点検する依頼"}, "見直してみるね。"},
	{Choice{"delegate_code", "コードを読んでみるね。：プログラム・実装の現状を調べる依頼"}, "コードを読んでみるね。"},
	{Choice{"delegate_fix", "直してみるね。：既に明確な不具合や誤りの修正。原因を探すだけの依頼ではない"}, "直してみるね。"},
	{Choice{"delegate_diagram", "図にしてみるね。：構造や流れを図で表す依頼"}, "図にしてみるね。"},
	{Choice{"delegate_example", "具体例を考えるね。：例示や具体的なシナリオを求める問い"}, "具体例を考えるね。"},
	{Choice{"delegate_steps", "順を追って考えるね。：手順や操作方法、段階を理解したい問い"}, "順を追って考えるね。"},
	{Choice{"delegate_reason", "理由を考えてみるね。：なぜそうなるかを尋ねる問い"}, "理由を考えてみるね。"},
	{Choice{"delegate_difference", "違いを整理するね。：2つ以上の概念・仕様の違いの説明"}, "違いを整理するね。"},
	{Choice{"delegate_definition", "意味を整理してみるね。：用語や概念が何を指すかの質問"}, "意味を整理してみるね。"},
	{Choice{"delegate_rewrite", "言い方を変えてみるね。：文章・説明を別の表現に直す依頼"}, "言い方を変えてみるね。"},
	{Choice{"delegate_resume", "続きからだね。：途中だった依頼や話題を明示的に再開する場合"}, "続きからだね。"},
	{Choice{"delegate_reference_ack", "ああ、あれね。：以前の対象や話題を指し示して依頼を再開した場合"}, "ああ、あれね。"},
	{Choice{"delegate_target_switch", "あ、そっちね。：対象を明示的に別のものへ訂正した場合"}, "あ、そっちね。"},
	{Choice{"delegate_add_ack", "うん、そこもね。：条件や項目を追加する依頼に軽く相槌を打つ場合"}, "うん、そこもね。"},
	{Choice{"delegate_priority_ack", "そこからだね。：どの項目から取りかかるか優先順位を指定された場合"}, "そこからだね。"},
	{Choice{"delegate_scope_ack", "それだけだね。：今回の作業範囲を限定された場合"}, "それだけだね。"},
	{Choice{"delegate_direction_ack", "そういう方向ね。：今後の方針や方向性を明確にされ、処理が必要な場合"}, "そういう方向ね。"},
	{Choice{"delegate_insight_ack", "いい視点だね。：新しい観点や仮説について意見・検討を求められた場合"}, "いい視点だね。"},
	{Choice{"delegate_key_point_ack", "そこは大事だね。：重要な条件や懸念点を挙げて対応を求められた場合"}, "そこは大事だね。"},
	{Choice{"delegate_realization", "あ、そっか。：指摘を受けて理解し直し、次の回答や処理が必要な場合"}, "あ、そっか。"},
	{Choice{"delegate_discussion", "一緒に考えてみよう。：結論が決まっていない相談や議論を始める場合"}, "一緒に考えてみよう。"},
	{Choice{"delegate_thought_pause", "そうだなあ。：即答せずに少し考える必要のある質問への自然な間"}, "そうだなあ。"},
}

const routeInstructions = `
委譲する場合、発話の短さではなく、実際に完了させる仕事全体（直前の依頼・追加条件・訂正を含む）の難易度を選ぶ。
- low: 単純で明確な単一操作（照明・音量・モード変更など）、単純な計算や短い既知の情報、単一の明確な項目を確認するだけ。複数条件や追加判断が必要ならlowにしない。
- medium: 標準的な調査・確認、過去の会話や設定を調べて答える依頼、複数の予定・条件・手順・ツールを扱う作業、実行結果や進捗の確認、内容を考えて文章やウィジェットを作る作業、調査や複数手順の作業の修正・再実行。単純な一つの操作の訂正はlowのままでよい。lowかmediumで迷えばmedium。
- high: 専門的で難しい説明、設計・原因究明、複雑な比較や根拠の突合、影響が大きい操作など、より深い推論が必要な作業。標準的な作業はmediumでよい。
ユーザーが特定の難易度を指定したら、その依頼の振り分けで指定を尊重する。訂正や続きの依頼に新しい難易度指定がなくても、元の仕事の難易度を引き継ぐ。
最後に、確認質問を受けていない単なる相槌と確認に答える発話を比較する。U「店を調べて」A「調べてみるね」U「はい、大丈夫です」なら ignore。U「店を調べて」A「駅前だけ探せばいい？」U「はい、大丈夫です」なら medium。この2例は文言ではなく直前のAが実際に尋ねた質問の有無の違いで判定する。`
const phraseInstructions = "振り分けはすでに確定しています。提示された選択肢の中から最も自然な一次応答を1つ選ぶ。委譲ありの場合は実行前の短い相槌・理解・自然な間でもよく、処理完了を意味しない。"

var routeChoices = []Choice{
	{"ignore", "応答不要。独り言・無関係な音声・確認質問のない処理中の相槌（はい、大丈夫です等）。未回答の確認質問への返事は除く"},
	{"respond", "定型応答だけで完結する挨拶、お礼、雑談、聞き返し。未完了の依頼に関する確認への返事は除く"},
	{string(types.BrainTierLow), "頭脳AIへ委譲：単純な単一操作、短い既知情報"},
	{string(types.BrainTierMedium), "頭脳AIへ委譲：標準の調査、複数条件・手順、作業結果・進捗、文脈を引き継ぐ修正"},
	{string(types.BrainTierHigh), "頭脳AIへ委譲：難しい説明、設計、原因究明、複雑な比較"},
}

type Client struct {
	APIKey, Endpoint, Model string
	Instructions            string
	HTTP                    *http.Client
	Phrases                 *PhraseStore
	Usage                   *aiusage.Store
	Recent                  []Result // 直近の採用済み定型応答。呼び出しごとのスナップショット。
}
type Result struct {
	Reply    string
	Pattern  string
	Delegate bool
	Tier     types.BrainTier
}
type question struct {
	Type         string   `json:"type"`
	Name         string   `json:"name"`
	Instructions string   `json:"instructions"`
	Choices      []Choice `json:"choices"`
}

// 保存済み定型文のIDは変更しない。
func patternChoice(p Pattern, delegate bool) Choice {
	if delegate {
		return Choice{"delegate__" + strings.TrimPrefix(p.Value, "delegate_"), "頭脳AIに委譲し、実行前に一次応答：" + p.Description}
	}
	return Choice{"respond__" + p.Value, "委譲せず定型文で応答：" + p.Description}
}

func (c Client) Decide(ctx context.Context, history, notes, transcript, origin string) (Result, error) {
	if strings.TrimSpace(transcript) == "" {
		return Result{}, nil
	}
	if c.Endpoint == "" {
		c.Endpoint = Endpoint
	}
	if c.Model == "" {
		c.Model = Model
	}
	if c.HTTP == nil {
		c.HTTP = &http.Client{Timeout: 10 * time.Second}
	}
	// 前回と共通する履歴の先頭はそのまま、都度変わる注意と今回の発話を末尾に置く。
	input := history + "\n" + notes + "\nuser: " + transcript
	rules, phraseRules := instructions, phraseInstructions
	if extra := strings.TrimSpace(c.Instructions); extra != "" {
		rules += "\n## ユーザーの追加指示（定型選択と上の振り分けルールに反しない範囲で適用）\n" + extra + "\n定型に含まれない内容の回答・操作を必要とする場合は頭脳AIへ委譲する。"
		phraseRules += "\n## ユーザーの追加指示（ここで提示された定型文の選択に限り適用）\n" + extra
	}
	route, err := c.choose(ctx, input, rules+routeInstructions, routeChoices, origin, "voice_route")
	if err != nil || route == "ignore" {
		return Result{}, err
	}
	result := Result{}
	selectedPatterns := patterns[:len(patterns)-ackCount]
	if route != "respond" {
		result.Delegate = true
		result.Tier = types.BrainTier(route)
		selectedPatterns = patterns[len(patterns)-ackCount:]
	}
	choices := make([]Choice, 0, len(selectedPatterns))
	for _, p := range selectedPatterns {
		if !c.recentPattern(p) {
			choices = append(choices, patternChoice(p, result.Delegate))
		}
	}
	selected, err := c.choose(ctx, input, phraseRules, choices, origin, "voice_phrase")
	if err != nil {
		// 委譲の選択はすでに確定している。一次応答の失敗だけでユーザーの依頼を捨てない。
		return result, err
	}
	for _, p := range selectedPatterns {
		if patternChoice(p, result.Delegate).Value == selected {
			result.Pattern = p.Value
			result.Reply = p.Text
			if texts := c.Phrases.Variants(p.Value); len(texts) > 0 {
				result.Reply = texts[rand.IntN(len(texts))]
			}
			return result, nil
		}
	}
	return result, fmt.Errorf("判断AIの定型応答が不正です")
}

// recentPattern は直近のパターンIDと、別パターンでも同じ文になり得る候補を除く。
func (c Client) recentPattern(p Pattern) bool {
	for _, recent := range c.Recent {
		if recent.Pattern == p.Value {
			return true
		}
		texts := c.Phrases.Variants(p.Value)
		if len(texts) == 0 {
			texts = []string{p.Text}
		}
		for _, text := range texts {
			if text == recent.Reply {
				return true
			}
		}
	}
	return false
}

func (c Client) choose(ctx context.Context, input, rules string, choices []Choice, origin, purpose string) (string, error) {
	qs := []question{{"choice", "turn", rules, choices}}
	body, err := json.Marshal(map[string]any{"model": c.Model, "input": []map[string]any{{"role": "user", "content": []map[string]any{{"type": "input_text", "text": input}}}}, "questions": qs})
	if err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.Endpoint, bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("Authorization", "Bearer "+c.APIKey)
	req.Header.Set("Content-Type", "application/json")
	start := time.Now()
	call := aiusage.Call{Origin: origin, AI: aiusage.Decision, Model: c.Model, Purpose: purpose, Class: aiusage.Ordinary, Standard: aiusage.StandardEndpoint(c.Endpoint), Status: "pending", Started: start}
	if origin != "" {
		call.ID = origin + "/" + purpose
	}
	c.Usage.Start(call)
	selected, usage, err := c.send(req, choices)
	elapsed := time.Since(start).Milliseconds()
	call.ElapsedMS = &elapsed
	call.Usage = usage
	call.Status = "completed"
	if err != nil {
		call.Status = "failed"
	}
	if ctx.Err() != nil && err != nil {
		call.Status = "cancelled"
	}
	c.Usage.Finish(call)
	return selected, err
}

func (c Client) send(req *http.Request, choices []Choice) (string, *aiusage.Usage, error) {
	res, err := c.HTTP.Do(req)
	if err != nil {
		return "", nil, err
	}
	defer res.Body.Close()
	if res.StatusCode >= 300 {
		raw, _ := io.ReadAll(res.Body)
		return "", nil, openaiapi.ResponseError(res.Status, raw)
	}
	var out struct {
		Answers []struct{ Name, Type, Choice string }
		Usage   *aiusage.Usage
	}
	if err := json.NewDecoder(res.Body).Decode(&out); err != nil {
		return "", nil, err
	}
	if len(out.Answers) != 1 || out.Answers[0].Name != "turn" || out.Answers[0].Type != "choice" {
		return "", out.Usage, fmt.Errorf("判断AIの応答が不正です")
	}
	for _, choice := range choices {
		if out.Answers[0].Choice == choice.Value {
			return choice.Value, out.Usage, nil
		}
	}
	return "", out.Usage, fmt.Errorf("判断AIの選択肢が不正です")
}
