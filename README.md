# smart-speaker

<!--
README は、このリポジトリが何をするものか、主な機能や構成はどうなっているかといった大枠を手早く把握するための文書にする。変更履歴や内部仕様を網羅する場所にはしない。

構成図と会話フローは、部品の役割やつながりを手早く理解するために README に置く。コンポーネント名やイベント名は、図・コード・開発時の会話で同じものを指す共通用語になる。技術的な名前であることだけを理由に、細部とみなして削らない。

README は原則変更しない。次のいずれかに当たる場合だけ更新する。

1. リポジトリの主な用途が増減し、冒頭の概要を今のまま読むと、プロジェクトを何に使えるかを誤解する。既存の項目で同じ目的を達成できると分かるなら、手段が増えても追記しない。
   例：音声で会話するだけだったものが家電を操作できるようになったら書く。既存の画像送信で対応形式が増えたり、画像が自動縮小されたりするだけなら、概要には足さない。
2. 今の導入・起動・設定・認証・基本操作の説明に従うと、手順が失敗するか、記載どおりの結果にならない。
3. 対応環境や必須条件、制約が変わり、使えるかどうか、何を用意するか、どの操作を選ぶかの判断が変わる。

更新前に、読者の具体的な操作または判断と、直さない場合の誤りを一つ挙げる。挙げられなければ更新しない。
既存の説明が誤りになる場合はその箇所を直し、原則として別の項目を増やさない。
上の条件に当たらず、構成や流れを理解する助けにもならないしきい値・既定値、形式や品質、内部処理、細かな画面仕様は追記しない。
必要なら設定例、API・開発者向け文書、または PR 本文に記録する。

ディレクトリ構成は Git で追跡されるディレクトリだけを、ルートから2階層、internal/ の枝だけ3階層まで、漏れなく各1回載せる。
範囲内の追加・削除・改名、または役割が変わったときに更新する。各ディレクトリの役割を短く添え、ファイルや範囲外の階層、個別機能の箇条書きは載せない。
-->

スマートフォンのブラウザを音声入力・音声再生の端末として使う、Web ベースのスマートスピーカーです。

ブラウザのマイク音声を WebRTC で Go サーバーへ送り、サーバーが OpenAI の Realtime API で発話の検知と文字起こしを行います。
会話AI（Decisions API）は、文字起こしを受けて、定型文で答えるか、応答しないか、調べもの・説明・操作などが必要なら頭脳AI（Responses API）に任せるかを判断します。
どちらの返答も、別のコンテナで動く音声合成のアダプタ（VOICEVOX・ElevenLabs）で音声にして、WebRTC でブラウザへ返して再生します。

## すぐに起動する

```sh
cp config.sample.yaml config.yaml
cp .env.sample .env  # OPENAI_API_KEY に OpenAI の API キーを書く
docker compose up --build
```

`http://localhost:5173/app` を開きます。
設定や外部サービスとの連携は、下の手順書を参照してください。

## 手順書

- [セットアップとローカル起動](docs/setup.md)：設定、起動、テスト、外部サービス連携の設定
- [本番環境へのデプロイ](docs/deploy.md)
- [agent-bridge](services/agent-bridge/README.md)：Claude Code・Codex 連携のために Mac で常駐させるブリッジ
- [ファイル処理用シェル](services/shell-runner/README.md)：大きなツール結果を隔離した環境で処理する場合の設定
- [tts-voicevox](services/tts-voicevox/README.md)・[tts-elevenlabs](services/tts-elevenlabs/README.md)：音声合成のアダプタ

設定の全項目と既定値は [config.sample.yaml](config.sample.yaml) にあります。

## ディレクトリ構成

```text
.
├── .github/                       # GitHubのPRテンプレート
├── cmd/                           # 実行コマンド
│   ├── local-verify-realtime/      # 外部APIを使わない検証サーバー
│   └── smart-speaker/             # 本体サーバーの起動とHTTP API
├── docs/                          # 導入・運用の文書
├── extensions/chrome/             # Chrome拡張（音声会話とブラウザ操作）
├── internal/                      # 本体の内部実装
│   ├── app/                       # アプリの設定とシステムプロンプト
│   ├── components/                # 会話処理のコンポーネント
│   │   ├── audioframe/            # 音声のフレーム分割
│   │   ├── audiopace/             # 音声フレームの送信時刻調整
│   │   ├── brain/                 # 頭脳AIによる応答とツール呼び出し
│   │   ├── conversationclock/     # 会話の経過時間の管理
│   │   ├── conversationflow/      # 会話ターンの進行
│   │   ├── conversationrecorder/  # 会話記録の保存と配信
│   │   ├── gateway/               # 外部から処理グラフへの入力
│   │   ├── realtime/              # 音声入力と会話AIの連携
│   │   ├── decision/              # 振り分けと定型応答の選択・口調の永続化
│   │   ├── rtcout/                # WebRTCへの音声出力
│   │   ├── rtcpeer/               # WebRTC接続と音声入力
│   │   ├── schedule/              # 処理グラフ上のスケジュール実行
│   │   ├── speechsegment/         # 読み上げ文の区切り
│   │   ├── tts/                   # 音声合成
│   │   ├── vadgate/               # 待機中の発話検知と音声送信の開始
│   │   └── wschat/                # WebSocketによる画面連携
│   ├── conversation/              # 会話文脈の組み立て
│   │   └── attachments/           # 添付画像の検証と保存前処理
│   ├── eventqueue/                # イベント受け渡しのキュー
│   ├── features/                  # 本体に組み込む機能
│   │   ├── actions/               # 自作アクションの管理と実行
│   │   ├── aiusage/               # AI利用量と推定費用の計測・集計
│   │   ├── conversation/          # 会話の投稿、共有履歴のAPI、会話履歴の検索
│   │   ├── display/               # 接続中の端末と機能ごとの選択先の管理
│   │   ├── events/                # 外部HTTPのイベント受信・会話へのイベント発行
│   │   ├── generation/            # 応答世代の管理
│   │   ├── globalstate/           # 任意のグローバル状態の管理
│   │   ├── historyimage/          # 履歴の添付画像の再利用
│   │   ├── memory/                # 長期メモリの作成と管理
│   │   ├── participants/          # 外部の会話相手の管理
│   │   ├── playbackpause/         # 読み上げの一時停止
│   │   ├── reminders/             # 頭脳AIへの対応依頼
│   │   ├── schedules/             # スケジュールの状態管理と実行
│   │   ├── screencapture/         # 画面・カメラ共有セッション
│   │   ├── screenoperation/       # 画面操作の会話記録
│   │   ├── screenupdates/         # 会話 WebSocket で画面に設定と更新通知を配信
│   │   ├── progressspeech/        # 作業途中の短い返答
│   │   ├── theme/                 # 画面の配色設定
│   │   ├── ttsselection/          # 読み上げ音声の選択
│   │   ├── wakemode/              # まどろみ状態の管理
│   │   └── whiteboard/            # ホワイトボード・ウィジェットへの書き込み
│   ├── graph/                     # 処理グラフの接続と実行
│   ├── localverify/               # 外部APIを置き換える検証用サービス
│   ├── openaiapi/                 # OpenAI API共通のエラー処理
│   ├── plugin/                    # プラグインの共通インターフェース
│   ├── plugins/                   # プラグインの実装
│   │   ├── browser/               # Chrome拡張への操作要求と結果の受け渡し
│   │   ├── claudecode/            # Claude Code・Codexとの連携
│   │   ├── mcp/                   # MCPサーバーとの連携
│   │   ├── playbackvolume/        # 全端末共通の再生音量
│   │   ├── shell/                 # ファイル処理の依頼と結果通知
│   │   └── switchbot/             # SwitchBot機器との連携
│   ├── resultfile/                # 大きなツール結果のファイル参照
│   ├── shellinspect/              # シェル実行環境の状態を取得する共通型
│   ├── states/                    # 本体の状態ストア
│   │   ├── conversationhistory/   # 会話記録と添付画像の保存
│   │   ├── globalsettings/        # 全端末共通の設定ストア
│   │   └── statefile/             # ストアで共有するJSON・JSONLの入出力
│   ├── tools/                     # ツールの共通基盤
│   │   ├── execution/             # ツールの実行処理
│   │   ├── javascript/            # アクション用JavaScriptの実行
│   │   └── registry/              # ツールの登録と公開
│   ├── types/                     # 会話記録やイベントの共通型
│   └── wskeepalive/               # WebSocket接続の無応答の検知
├── scripts/                       # 本体のデプロイと停止
├── services/                      # 本体と別に起動するサービス
│   ├── agent-bridge/              # Claude Code・Codex連携のブリッジ
│   ├── playwright-mcp/            # Chromeに接続するPlaywright MCP
│   ├── shell-runner/              # 隔離したファイル処理環境
│   ├── tts-elevenlabs/            # ElevenLabs用の音声合成アダプタ
│   └── tts-voicevox/              # VOICEVOX用の音声合成アダプタ
└── web/                           # ブラウザの画面
    ├── public/                    # ブラウザに配信する静的ファイル
    └── src/                       # Reactのアプリケーションコード
```

## コンポーネントとデータの流れ

### 音声の流れ

```mermaid
flowchart LR
    browser{{"ブラウザ<br/>web/"}}
    chat["wschat<br/>画面連携"]
    rtSession["realtime-session<br/>Realtime連携（セッションの管理）"]
    rtIn["realtime-input<br/>Realtime連携（音声入力・判断AIとの連携）"]
    rtOut["realtime-response<br/>Realtime連携（読み上げ）"]
    clock["conversationclock<br/>会話の時計（下の「会話」の図）"]
    flow["conversationflow<br/>会話の流れ（下の「会話」の図）"]
    decisionsAPI{{"OpenAI Decisions API"}}
    openaiRealtime{{"OpenAI Realtime API<br/>wss://api.openai.com/v1/realtime"}}
    ttsAdapter{{"音声合成のアダプタ<br/>tts.providers の URL<br/>（tts-voicevox・tts-elevenlabs）"}}

    subgraph g0["音声入力"]
        peer["rtcpeer<br/>WebRTC接続"]
        vadGate("vadgate<br/>realtime-input 内の発話検知")
    end

    subgraph g1["音声出力"]
        segment["speechsegment<br/>発話区切り"]
        ttsNode["tts<br/>音声合成"]
        frame["audioframe<br/>音声フレーム分割"]
        pace["audiopace<br/>送信時刻調整"]
        output["rtcout<br/>WebRTC音声送信"]
    end

    subgraph g2["ストア"]
        generationStore[("generation<br/>応答世代")]
        pauseStore[("playbackpause<br/>読み上げの一時停止")]
        wakeModeStore[("wakemode<br/>半覚醒の状態")]
        globalSettings[("globalsettings<br/>全端末共通の設定")]
        displayStore[("display<br/>接続端末・利用可能な機能・機能ごとの選択（メモリのみ）")]
    end

    generationFilter("generation.AttachFilter<br/>古い世代の応答を捨てるフック")
    holdFilter("playbackpause.AttachHold<br/>止めている間は受け取りを待たせるフック<br/>（世代のフックより先に効く）")

    browser ==>|"WebRTC<br/>マイク音声"| peer
    browser <==>|"WebSocket<br/>画面・WebRTC制御"| chat
    output ==>|"WebRTC<br/>応答音声"| browser
    rtSession <==>|"WebSocket<br/>会話セッションの接続・張り直し<br/>（rtSession・rtIn・rtOut で1本を共有）"| openaiRealtime
    rtIn <==>|"WebSocket<br/>音声入力と文字起こし（共有の接続）"| openaiRealtime
    rtIn <-->|"HTTP: 文字起こしと会話の文脈／振り分けと定型文ID"| decisionsAPI
    rtOut <==>|"WebSocket<br/>読み上げた文を会話へ追加（共有の接続）"| openaiRealtime
    chat -->|"EventRTCSignal<br/>WebRTC制御"| peer
    peer -->|"EventRTCSignal<br/>WebRTC制御"| chat
    peer -->|"EventRTCPeerAudioFrame<br/>マイク音声フレーム"| rtIn
    peer -->|"EventRTCPeerOutputSink<br/>端末の接続・切断（接続がなければセッションを閉じる）"| rtSession
    peer -->|"EventRTCPeerOutputSink<br/>音声送信先"| output
    peer -->|"EventRTCPeerOutputSink<br/>会話端末の切断時に無音待ちを取り消す"| flow
    rtIn -->|"EventSpeechStart<br/>話し始めたら無音待ちを取り消す"| flow
    rtIn <-.->|"待機中の音声を判定し、発話を検知したら送信を始める"| vadGate
    rtOut -->|"EventResponseText<br/>応答テキスト"| segment
    segment -->|"EventTimelineItem<br/>発話項目<br/>EventAgentTimelineEnd<br/>応答終了"| ttsNode
    ttsNode -->|"EventPlayableSpeech<br/>合成音声<br/>EventAgentTimelineEnd<br/>応答終了"| frame
    frame -->|"EventAudioFrame<br/>音声フレーム"| pace
    pace -->|"EventAudioFrame<br/>音声フレーム"| output
    output -->|"EventAudioSent<br/>音声送信済み"| rtOut
    output -->|"EventAudioSent<br/>音声送信済み"| chat
    rtOut -->|"EventPlaybackMarker<br/>返答の最後の音声位置"| chat
    rtIn -->|"EventGenerationChanged<br/>応答世代の変更<br/>EventSpeechStart<br/>発話開始<br/>EventSpeechEnd<br/>発話終了"| chat
    flow -->|"EventGenerationChanged<br/>割り込みと判定して世代を進めた"| chat
    rtSession -->|"EventRealtimeStatus<br/>Realtime接続状態<br/>EventVADWaiting<br/>発話検知の待機状態"| chat
    ttsNode <==>|"HTTP<br/>音声合成（テキスト → WAV）"| ttsAdapter
    generationStore -.->|"現在の世代"| generationFilter
    rtIn <-.->|"世代の更新・判定"| generationStore
    rtOut <-.->|"世代の更新・判定"| generationStore
    flow <-.->|"割り込みと判定したら世代を進める"| generationStore
    rtIn -.->|"話し始めで止める<br/>話し終わりに自動再開を予約"| pauseStore
    flow -.->|"応答の要否に応じて再開"| pauseStore
    pauseStore -.->|"止めているか"| holdFilter
    holdFilter -.->|"一時停止中は待機"| pace
    generationFilter -.->|"古い世代の破棄"| segment
    generationFilter -.->|"古い世代の破棄"| ttsNode
    generationFilter -.->|"古い世代の破棄"| frame
    generationFilter -.->|"古い世代の破棄"| pace
    generationFilter -.->|"古い世代の破棄"| output
    generationFilter -.->|"古い世代の破棄"| chat
    rtIn -.->|"まどろみ・半覚醒の参照"| wakeModeStore
    rtOut -.->|"remind・本人の文字投稿への返答時に半覚醒にする"| wakeModeStore
    rtSession -.->|"まどろみモードの切り替えで張り直す"| wakeModeStore
    clock -->|"DozeAction<br/>会話が途切れたら、まどろみに戻す"| wakeModeStore
    wakeModeStore <-.->|"まどろみ設定"| globalSettings
    globalSettings -.->|"選択した音声合成（tts.Selectorが参照）"| ttsNode
    browser <-.->|"音声合成の参照・切替"| globalSettings
    chat <-.->|"端末の登録・利用可能な機能・選択"| displayStore
    capture["screencapture<br/>画面・カメラキャプチャ"] -.->|"共有許可・取得先（画面／カメラ）"| displayStore
    browserControl["browser<br/>Chrome操作"] -.->|"操作可否・操作先"| displayStore
    rtIn -.->|"会話する端末の音声だけ送る<br/>替わったら未確定の音声を捨てる"| displayStore
    output -.->|"会話する端末にだけ送る"| displayStore
```

### 会話

```mermaid
flowchart LR
    recorder["conversationrecorder<br/>会話の記録"]
    flow["conversationflow<br/>会話の流れ"]
    clock["conversationclock<br/>会話の時計"]
    brain["brain<br/>頭脳AI"]
    openaiResponses{{"OpenAI Responses API<br/>https://api.openai.com/v1/responses"}}
    rtSession["realtime-session<br/>Realtime連携（セッションの管理）"]
    rtIn["realtime-input<br/>Realtime連携（音声入力・判断AIとの連携）"]
    rtOut["realtime-response<br/>Realtime連携（読み上げ）"]
    toolset["ツール<br/>（下の図）"]
    scheduler["schedule<br/>スケジュール"]
    runner("script.Runner<br/>アクション実行")
    memoryCreator("memory.CreatorHook<br/>古い会話のメモリ化")
    gateway["gateway<br/>グラフの外との境目"]
    userAPI("本人の文字・画像投稿<br/>POST /api/conversation/user")
    conversationAPI("外部の会話相手との入出力<br/>POST・GET /api/conversation")
    participant{{"外部の会話相手"}}
    screenOperation("screenoperation<br/>画面操作の記録")
    externalEventsAPI("外部イベント受信<br/>POST /api/events")
    hub2Watcher("【SwitchBot】<br/>Hub 2 の監視<br/>起動時と1分おき")
    motionWebhook("【SwitchBot】<br/>人感センサーの Webhook<br/>POST webhook_url のパス")
    switchBot{{"SwitchBot API<br/>https://api.switch-bot.com"}}
    chat["wschat<br/>画面連携"]
    browser{{"ブラウザ<br/>web/"}}

    subgraph g0["ストア"]
        historyStore[("conversationhistory<br/>会話履歴")]
        memoryStore[("memory<br/>長期メモリ")]
        scheduleStore[("schedules.Store<br/>スケジュール")]
        participantStore[("participants<br/>会話相手と返答先")]
        generationStore[("generation<br/>応答世代")]
        usageStore[("aiusage<br/>AI利用量と推定費用")]
    end

    memoryCreator <==>|"HTTPS<br/>メモリ抽出"| openaiResponses
    brain <==>|"HTTPS<br/>推論・ツール呼び出しの指示・組み込みの Web 検索"| openaiResponses
    browser -->|"文字・画像の投稿"| userAPI
    userAPI -->|"Deliver<br/>文字への応答依頼・応答を求めない情報の追加"| gateway
    userAPI & brain -.->|"添付画像の保存"| historyStore
    participant <==>|"HTTP<br/>名前付きの投稿・履歴と返答の取得"| conversationAPI
    conversationAPI -->|"Deliver<br/>名前付きの投稿への応答依頼"| gateway
    conversationAPI -.->|"相手の名前の登録"| participantStore
    historyStore -.->|"指定相手宛の返答を含む共有履歴"| conversationAPI
    participantStore -.->|"選べる返答先"| brain
    generationStore -.->|"古い世代の推論を打ち切る判定"| brain
    rtIn & brain & memoryCreator -.->|"API利用量の記録"| usageStore
    clock -.->|"利用量をまとめる会話の開始・終了"| usageStore
    browser -->|"設定変更・メモリやスケジュールの操作"| screenOperation
    screenOperation -->|"Deliver<br/>応答を求めず操作を記録"| gateway
    rtIn -->|"EventVoiceDecision<br/>書き起こし・一次返答・委譲判断"| flow
    flow -->|"EventConversationInput{ModelAlreadyKnows: true}<br/>ユーザーの書き起こし"| recorder
    rtOut -->|"EventConversationInput{ModelAlreadyKnows: true}<br/>モデルの発話・遮られた記録（割り込みと判定されたあとに足す）"| recorder
    brain -->|"EventConversationInput{ModelAlreadyKnows: true}<br/>ツールの記録・読み上げない補足"| recorder
    brain -->|"EventBrainDecision<br/>話す内容と応答制御"| flow
    recorder -->|"EventConversationInput<br/>保存した記録"| flow
    flow -->|"EventConversationActive<br/>会話AIが返答するか、頭脳AIに任せた"| clock
    rtIn -->|"EventConversationActive<br/>タップでの半覚醒・リマインダーからの話しかけ"| clock
    clock -->|"TalkAction<br/>最後の会話時刻を通知"| rtSession
    rtSession -->|"EventConversationInput{ModelAlreadyKnows: true}<br/>会話AIの文脈が変わる目印"| recorder
    clock -->|"IdleAction<br/>会話が途切れたら、古い会話をメモリ化させる"| memoryCreator
    chat -->|"EventPlaybackAcknowledged<br/>会話する端末からの再生完了確認"| flow
    flow -->|"EventBrainRequest<br/>会話AIが追加の回答や処理を任せた依頼<br/>応答を求める記録（ModelShouldRespond）への対応<br/>頭脳AIが続きを希望した返答の再生完了後の無音"| brain
    brain -->|"ツール呼び出し"| toolset
    flow -->|"EventGenerationChanged<br/>割り込みによる中断の記録を依頼<br/>EventResponseRequest<br/>読み上げる本文・読み上げない補足<br/>EventVoiceTurnSettled<br/>音声発話への対応終了"| rtOut
    recorder -->|"EventConversationInput<br/>応答を求めない本人の文字入力だけ参考情報にする"| rtOut
    flow -->|"EventScheduleTrigger<br/>購読条件に使うデータ"| scheduler
    scheduler -->|"紐付いたアクションをevent引数で実行"| runner
    runner -->|"アクションの呼び出しと結果・失敗"| scheduler
    scheduler -->|"EventConversationInput<br/>開始・結果・失敗・remind"| recorder
    toolset -->|"Deliver<br/>Claude Code・Codex・シェルの通知<br/>publish_event のイベント<br/>会話からの remind の対応依頼<br/>過去の画像の再添付"| gateway
    externalEventsAPI -->|"Deliver<br/>任意のイベント名・ペイロード（応答不要）"| gateway
    hub2Watcher <==>|"HTTPS<br/>温度・湿度・明るさの取得"| switchBot
    hub2Watcher -->|"Deliver<br/>温度・湿度・明るさの段階の変化"| gateway
    motionWebhook -->|"HTTPS<br/>送信先の登録（起動時、未登録なら）"| switchBot
    switchBot -->|"HTTPS（公開した webhook_url）<br/>機器の状態の変化"| motionWebhook
    motionWebhook -->|"Deliver<br/>人を検知した"| gateway
    gateway -->|"EventConversationDelivery<br/>外部入力と、保存しない返答先・購読データ"| flow
    flow -->|"EventConversationInput<br/>保存する会話の記録"| recorder
    memoryCreator -->|"Deliver<br/>メモリ化したことの通知"| gateway
    recorder -.->|"記録の保存"| historyStore
    memoryCreator <-.->|"過去の履歴が上限を超えたら<br/>古い会話の読み出し<br/>メモリ化した記録の退避"| historyStore
    historyStore -.->|"推論に渡す未退避の履歴<br/>過去分はフラグに応じて見出しだけ"| brain
    memoryStore -.->|"推論に渡す長期メモリ"| brain
    memoryCreator <-.->|"保存済みメモリの参照<br/>抽出結果の追加、更新、削除"| memoryStore
    recorder -->|"EventConversationRecordAdded<br/>画面に出す記録の追加"| chat
    rtIn -->|"EventVoiceDecision<br/>発話と世代を吹き出しに配信"| chat
    chat ==>|"WebSocket<br/>履歴の記録・発話の吹き出しをそれぞれ配信"| browser
    scheduler <-.->|"期限の来たスケジュールの読み出し・次回時刻の保存"| scheduleStore
```

### アクションとツール

```mermaid
flowchart LR
    brain["brain<br/>頭脳AI"]
    scheduler["schedule<br/>スケジュール"]
    runner("script.Runner<br/>アクション実行")
    gateway["gateway<br/>グラフの外との境目"]

    claudeCodeTool["【Claude Code】<br/>ask_claude_code<br/>answer_claude_code_permission<br/>cancel_claude_code<br/>list_claude_code_sessions<br/>read_claude_code_session<br/>（agentbridge.Service）"]
    codexTool["【Codex】<br/>ask_codex<br/>answer_codex_permission<br/>cancel_codex<br/>list_codex_sessions<br/>read_codex_session<br/>（agentbridge.Service）"]
    shellTool["【シェル】<br/>run_shell<br/>ファイル処理"]
    mcpTool["【MCP】<br/>&lt;サーバー名&gt;__&lt;ツール名&gt;<br/>config.yaml に登録したサーバーのツール"]
    switchBotTool["【SwitchBot】<br/>switchbot_execute_scene<br/>switchbot_list_scenes"]
    stateTool["list_global_states / get_global_state<br/>set_global_state / delete_global_state"]
    stateStore[("globalstate<br/>任意の共有状態")]
    memoryTool["list_memories<br/>add_memory<br/>update_memory<br/>delete_memory<br/>長期メモリ"]
    wakeModeTool["get_wake_mode<br/>set_wake_mode<br/>まどろみモード"]
    ttsTool["get_tts<br/>set_tts<br/>読み上げ音声の選択"]
    themeTool["set_theme<br/>画面の色"]
    displayTool["list_display<br/>select_display<br/>会話する端末"]
    volumeTool["【再生音量】<br/>get_playback_volume<br/>set_playback_volume"]
    scheduleTool["register_schedule<br/>list_schedules<br/>show_schedule<br/>update_schedule<br/>delete_schedule<br/>test_schedule<br/>スケジュール"]
    historyQueryTool["query_conversation_history<br/>保存済み会話履歴の検索"]
    historyImageTool["read_conversation_image<br/>履歴にある画像を会話へ再添付"]
    progressSpeechTool["speak_progress<br/>長い作業の途中に一言"]
    eventTool["publish_event<br/>会話へのイベント発行"]
    remindTool["remind<br/>頭脳AIへ対応を依頼<br/>スケジュールでは先行記録と同じ待機列"]
    actionTool["list_actions<br/>show_action<br/>register_action<br/>update_action<br/>delete_action<br/>自作アクションの管理"]
    customAction["自作アクション・eval_js<br/>同期JavaScriptの関数本体<br/>名前で別のアクションも呼べる"]
    whiteboardTool["set_whiteboard / set_widget<br/>独立した表示枠への書き込み"]
    captureTool["capture_screen<br/>許可済みSafariの現在画面"]


    agentBridge{{"agent-bridge<br/>Claude Code・Codex連携（Mac）"}}
    shellRunner{{"shell-runner<br/>隔離したシェル実行環境"}}
    inputFiles[("共有ファイル<br/>MCPの大きな結果・取得したファイル")]
    historyStore[("conversationhistory<br/>会話履歴・添付画像")]
    mcpRemote{{"リモートの MCP サーバー<br/>Streamable HTTP（url）"}}
    mcpLocal{{"ローカルの MCP サーバー<br/>stdio の子プロセス（command）"}}
    mcpAuthServer{{"MCP サーバーの認可サーバー<br/>OAuth"}}
    mcpTokenStore[("【MCP】<br/>mcp_oauth.json<br/>OAuth のトークン")]
    switchBot{{"SwitchBot API<br/>https://api.switch-bot.com"}}
    memoryStore[("memory<br/>長期メモリ")]
    wakeModeStore[("wakemode<br/>半覚醒の状態")]
    globalSettings[("globalsettings<br/>全端末共通の設定")]
    displayStore[("display<br/>接続端末・利用可能な機能・機能ごとの選択（メモリのみ）")]
    scheduleStore[("schedules.Store<br/>スケジュール")]
    actionStore[("actions<br/>自作アクションの定義")]
    browser{{"ブラウザ<br/>web/"}}

    customAction <-.->|"自作アクションのみ定義の参照"| actionStore
    customAction -->|"Deliver（会話からの実行時）<br/>子アクションの実行記録（通常の表示では非表示）"| gateway
    actionTool <-.->|"一覧・詳細取得・追加・編集・削除"| actionStore
    historyImageTool -->|"Deliver<br/>画像を添付して、元の質問への回答を依頼"| gateway
    historyStore -.->|"退避済みも含む会話履歴"| historyQueryTool
    historyStore -.->|"添付画像IDの参照"| historyImageTool
    progressSpeechTool -->|"途中の返答を渡す"| brain
    remindTool -->|"Deliver（会話からの実行時）<br/>頭脳AIへの対応依頼"| gateway

    executor("execution.Executor<br/>ツールの共通実行器")
    brain -->|"公開されたツールの実行"| executor
    executor --> claudeCodeTool & codexTool & shellTool & mcpTool & switchBotTool
    executor --> memoryTool & stateTool & wakeModeTool & ttsTool & themeTool & displayTool & volumeTool
    executor --> scheduleTool & historyQueryTool & historyImageTool & progressSpeechTool & eventTool & remindTool
    executor --> actionTool & customAction & whiteboardTool & captureTool
    scheduler -->|"紐付いたアクションをevent引数で実行"| runner
    runner -->|"スクリプトからのツール呼び出し"| executor

    claudeCodeTool & codexTool <==>|"HTTP<br/>依頼・承認・取消・参照"| agentBridge
    agentBridge -->|"HTTP /api/agent-events<br/>承認依頼・完了・失敗の通知"| claudeCodeTool & codexTool
    claudeCodeTool & codexTool -->|"Deliver<br/>Claude Code・Codexの通知"| gateway
    shellTool <==>|"HTTP over Unix socket<br/>コマンドの実行・結果"| shellRunner
    shellTool -->|"Deliver<br/>非同期で実行した結果"| gateway
    mcpTool -.->|"共有先を設定した環境で大きな結果・取得ファイルを保存"| inputFiles
    inputFiles -.->|"読み取り専用で渡す"| shellRunner
    eventTool -->|"Deliver<br/>イベントの記録と購読スケジュールの起動<br/>model_should_respond=true なら頭脳AIへ対応を依頼"| gateway
    mcpTool <==>|"HTTP(S)<br/>tools/list（起動時・認可直後）・tools/call<br/>OAuth のサーバーにはアクセストークンを付ける"| mcpRemote
    mcpTool <==>|"stdio<br/>tools/list（起動時）・tools/call"| mcpLocal
    mcpTool <==>|"HTTPS<br/>トークンの更新"| mcpAuthServer
    mcpTool <-.->|"読み出し・更新後の保存"| mcpTokenStore
    switchBotTool <==>|"HTTPS<br/>シーン実行"| switchBot
    memoryTool <-.->|"一覧・追加・更新・削除"| memoryStore
    stateTool <-.->|"一覧・取得・比較更新・削除"| stateStore
    wakeModeTool <-.->|"参照・切替"| wakeModeStore
    wakeModeStore <-.->|"まどろみ設定"| globalSettings
    ttsTool <-.->|"現在値の取得・切替（tts.Selector経由）"| globalSettings
    displayTool <-.->|"参照・切替"| displayStore
    themeTool <-.->|"テーマの切替"| globalSettings
    volumeTool <-.->|"音量の参照・切替"| globalSettings
    scheduleTool <-.->|"登録・一覧・詳細取得・更新・削除"| scheduleStore
    whiteboardTool ==>|"既存の /ws/chat<br/>各表示枠の最新のブロック全体"| browser
    captureTool <==>|"既存の /ws/chat<br/>許可状態・要求ごとの静止画"| browser
```

### 画面（web/）

```mermaid
flowchart LR
    subgraph app["App 画面をまたぐ状態"]
        voice["useVoiceSession<br/>会話と画面の接続"]
        wake["useWakeMode<br/>まどろみ設定"]
        theme["useTheme<br/>画面の色（html の data-theme）"]
        volume["usePlaybackVolume<br/>再生音量"]
        state[("sessionReducer<br/>会話の状態")]
        screenUpdates["画面の設定・更新通知を振り分ける"]
    end
    subgraph io["React の外の会話・音声接続"]
        session["createVoiceSession<br/>接続の管理"]
        socket["createSocket<br/>再接続する WebSocket"]
        peer["createPeer<br/>マイク・WebRTC"]
        player["createAudioPlayer<br/>再生・音量"]
    end
    subgraph screens["画面"]
        subgraph live["BoardHomeScreen アプリ画面 /app"]
            whiteboard["BoardArea<br/>ウィジェット・ホワイトボード"]
            speakerPanel["speakerPanel<br/>自端末の音声パネル"]
        end
        subgraph settings["SettingsScreen 設定画面 /settings"]
            parts["状態表示・会話する端末・まどろみ・テーマ<br/>読み上げ音声・再生音量・会話相手・MCP サーバー"]
        end
        pages["ほかの画面<br/>メモリ・グローバル状態・スケジュール・アクション"]
        history["ConversationHistoryScreen<br/>会話履歴"]
        subgraph chatScreen["ChatScreen チャット画面 /chat"]
            textForm["TextMessageForm<br/>文字・画像の投稿"]
        end
        usage["UsageScreen<br/>AI利用量"]
        shellView["ShellInspectorScreen<br/>シェル実行環境"]
    end

    subgraph server["サーバー"]
        chat{{"wschat<br/>/ws/chat"}}
        rtc{{"rtcpeer・rtcout<br/>音声の送受信"}}
        httpAPI{{"HTTP API<br/>/api/*"}}
        oauthMCP{{"/oauth/mcp/*<br/>MCP サーバーの認可"}}
    end

    voice -->|"VoiceSession<br/>接続・切断・音量・端末の選択と名前"| session
    session -->|"SessionEvent<br/>出来事"| voice
    session -->|"createPeer・stop<br/>画面のビルドID確認後に作り、切断時に止める"| peer
    session -->|"createAudioPlayer・close<br/>画面のビルドID確認後に作り、切断時に止める"| player
    session <-->|"SocketHandlers<br/>開いた・閉じた・メッセージ"| socket
    peer -->|"attach<br/>受信した音声"| player
    voice <-.->|"出来事を反映"| state
    state -.->|"SessionState"| live
    state -.-> settings & history & chatScreen
    settings -->|"端末ごとの音声会話ON/OFF"| voice
    live -->|"入場時に音声ON"| voice
    chatScreen -->|"入場時に音声OFF"| voice
    wake -->|"WakeModeState"| live
    wake --> settings
    theme -->|"ThemeState<br/>ライト・ダークの切替"| settings
    volume -->|"PlaybackVolumeLevel<br/>再生音量の段階"| settings
    volume -->|"playbackVolumeGains<br/>再生音量の倍率"| voice

    socket <==>|"ServerMessage<br/>会話の記録・読み上げの進み・音声接続の取り決め<br/>displays・select_device・select_display・set_display_name<br/>端末一覧・機能ごとの選択・この端末の名前<br/>（名前は cookie に保存し、接続時にも送る）"| chat
    peer <==>|"マイク音声・応答音声"| rtc
    peer & player -->|"最後の音声の受信・再生完了を確認"| session
    session -->|"playback_ack<br/>再生完了を知らせる"| socket
    textForm -->|"POST /api/conversation/user<br/>文字・画像を投稿（画像だけなら応答を求めない）"| httpAPI
    wake ==>|"requestJSON<br/>/api/wake-mode・/api/wake-mode/wake<br/>半覚醒にする"| httpAPI
    voice <==>|"画面のメッセージ"| screenUpdates
    screenUpdates <==>|"設定の配信・変更"| wake & theme & volume
    shellView <==>|"表示中だけ更新通知を購読"| screenUpdates
    shellView ==>|"GET /api/shell/status で最新の状態を取得"| httpAPI
    settings <==>|"requestJSON<br/>/api/tts・/api/mcp/servers・/api/participants"| httpAPI
    history <==>|"requestJSON<br/>GET /api/conversation?since=…<br/>保存済みの履歴と容量の取得"| httpAPI
    usage <==>|"requestJSON<br/>/api/ai-usage"| httpAPI
    settings ==>|"location.href<br/>/oauth/mcp/start?server=…<br/>認可を始める（画面ごと移動し、終わると設定画面へ戻る）"| oauthMCP
    pages <==>|"requestJSON<br/>/api/memories・/api/global-states・/api/schedules・/api/actions"| httpAPI
```

## 会話フロー

カレンダーを調べる MCP ツールを設定した環境で、明日の予定を調べ、音声で返すまでの流れです。

1. ユーザーが「明日の予定を教えて」と話しかけます。
2. Realtimeの文字起こしモデルが「明日の予定を教えて」を確定します。判断AIは頭脳AIへの委譲と、一次応答の定型文IDを選びます。
3. システムは、一次応答の読み上げを先に頼み、再生が終わるのを待たずに頭脳AIに依頼を渡します。
4. 頭脳AIは作業が長引くと判断した場合、途中の一言を同じ読み上げ経路へ渡し、作業を続けます。頭脳AIが、予定を伝える話し言葉の本文と、読み上げない補足を分けて作ります。
5. 本文は Realtime で言い換えずに、一次応答と同じ分割・音声合成・再生の処理でユーザーに伝えます。判断AIに渡す履歴は、発話・読み上げ済みの返答・補足などの発行元が指定するフラグで選びます。

```mermaid
sequenceDiagram
    autonumber
    actor user as ユーザー（端末）
    participant rtin as realtime-input
    participant rtout as realtime-response
    participant rtapi as Realtime API
    participant decision as Decisions API
    participant recorder as conversationrecorder
    participant flow as conversationflow
    participant clock as conversationclock
    participant brain as brain
    participant rapi as Responses API
    participant cal as calendar__list_events<br/>（MCP のツール）
    participant speak as 読み上げ<br/>（segment・tts・output）

    user->>rtin: マイク音声（WebRTC）<br/>ユーザーの声を届ける
    rtin->>rtapi: input_audio_buffer.append<br/>声を Realtime に聞かせる
    rtapi-->>rtin: speech_started<br/>話し始めたので、読み上げを一時停止する（相槌かもしれないので、世代は進めない）
    rtapi-->>rtin: input_audio_buffer.committed<br/>話し終えたので、発話を会話に確定した
    rtapi-->>rtin: input_audio_transcription.completed<br/>専用モデルで確定した文字起こし
    rtin->>decision: 確定文とフラグで選んだ直近の会話
    decision-->>rtin: 振り分けと定型文ID
    rtin->>flow: EventVoiceDecision<br/>書き起こし・一次応答・委譲判断を渡す
    flow->>recorder: EventConversationInput<br/>書き起こした文だけを保存する
    recorder->>flow: EventConversationInput<br/>保存した発話を返す
    Note over flow: 新しい依頼に対応するため世代を進める<br/>相槌など応答しない発話なら、止めていた読み上げを続ける
    flow->>clock: EventConversationActive<br/>相手にする発話として時計を進める

    par 同時に進む①：一次応答（頭脳AIの答えを待つ間に話す）
        flow->>rtout: EventResponseRequest（Text: 一次応答）<br/>頭脳AIに任せる前に読み上げを頼む
        rtout->>rtapi: conversation.item.create<br/>一次応答を assistant の発話として会話に足す
        rtout->>speak: EventResponseText<br/>一次応答を読み上げさせる
        speak->>user: 音声（WebRTC）<br/>一次応答を聞かせる
    and 同時に進む②：頭脳AI（答えを用意する）
        flow->>brain: EventBrainRequest<br/>答えを用意させる
        brain->>rapi: 未退避の履歴・長期メモリ・ツール定義<br/>何をすべきか考えさせる
        rapi-->>brain: function_call calendar__list_events<br/>予定を見る必要があると判断した
        brain->>cal: ツールの実行<br/>明日の予定を取得する
        cal-->>brain: 実行の結果<br/>予定の一覧
        brain->>recorder: EventConversationInput<br/>ツールを使ったことを保存する
        brain->>rapi: function_call_output（previous_response_id で続ける）<br/>予定の一覧をもとに答えを考えさせる
        rapi-->>brain: 構造化レスポンス<br/>text: 読み上げる完成した文章、reference: 読み上げない補足
    end

    brain->>flow: EventBrainDecision<br/>答えと処理中だけ使う情報を渡す
    flow->>recorder: EventConversationInput<br/>用意した答えを履歴に保存させる
    recorder->>flow: EventConversationInput<br/>保存した答えを渡し、今のターンへの答えとして使わせる
    flow->>rtout: EventResponseRequest（Text・Reference）<br/>本文を直接読み上げ、補足を会話に入れる
    Note over flow: ターンを終える
    rtout->>rtapi: conversation.item.create<br/>本文と補足を会話に加える
    rtout->>speak: EventResponseText<br/>本文を言い換えず、一次応答と同じ処理で読み上げさせる
    speak->>user: 音声（WebRTC）<br/>答えを聞かせる
    rtout->>recorder: EventConversationInput<br/>音声を送信し終えた区切りごとに、その本文を保存させる
```
