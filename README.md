# smart-speaker

スマートフォンのブラウザを音声入力・音声再生の端末として使う、Web ベースのスマートスピーカーです。

ブラウザのマイク音声を WebRTC で Go サーバーへ送り、サーバーが OpenAI の Realtime API と会話します。
発話ごとに Decisions API で、求められていることに応じて振り分けます。短いやりとりや文章の再開・繰り返しは会話AI（Realtime API）が、情報への質問・説明・判断・操作は頭脳AI（Responses API）が読み上げる文章を作ります。
どちらの返答も同じ処理で短く区切り、別のコンテナで動く音声合成のアダプタ（VOICEVOX・ElevenLabs）で音声にして、WebRTC でブラウザへ返して再生します。

## 主な機能

- 音声での会話。話しはじめると、読み上げ中の返答を止めて聞き取ります
- ホーム画面の設定ボタンの下から文字でも話しかけられます。入力欄の左のボタンから画像を添付すると、画像の内容についても相談できます。音声会話と同じ履歴・記憶を使い、返事は選択中の接続された会話端末から音声で流れます
  - 外部からは `POST /api/conversation/user` に JSON を送れます。`{"text":"参考画像です","images":["data:image/png;base64,..."],"model_should_respond":false}` のように指定すると、返答せずに履歴に残し、あとから画像について質問できます。ホーム画面でも、画像だけを送ると同じように返答なしで履歴に残ります。`true` または省略時は通常どおり応答します。
- 読み上げ音声の切り替え：「TTSをElevenLabsに切り替えて」などと会話で頼めます
- ホワイトボード：調べた結果や補足を画面に書き出します
- 外部サービスの操作：SwitchBot での家電操作や Web 検索ができます
- MCP連携：MCP サーバーを設定ファイルに登録すると、会話で使える外部サービスや操作を追加できます
- 長期メモリ：会話からプロフィールや関心、相談の経緯や決定を抽出し、次の会話で使います。「覚えて」「忘れて」と頼むか、AIの提案に了承すると、その場で追加・変更・削除します（画面からも確認・編集できます）
- 過去の会話：「先月話した〇〇」「以前送った写真」などを、日時を指定して読み返せます
- スケジュール：「10分後に起こして」「平日8時に〜して」などと会話から登録できます
- 状況に応じた自動実行：現在地や室温の変化、人感センサーの検知をきっかけに、通知や家電操作を実行できます
- 自作アクション：複数の操作を JavaScript でまとめ、会話やスケジュールから繰り返し呼び出せます
- まどろみモード：発話には反応せず、文字入力・キャラクターエリアのタップ・リマインダーからの話しかけで半覚醒になり、会話が途切れるとまどろみに戻ります
- 複数の端末：つないだまま、会話の音声（マイクと読み上げ）を受け持つ端末を1台選びます。設定画面か会話で切り替えられ、選ばなければ最後に接続した端末が受け持ちます
- 画面操作の共有：音量の変更や会話端末の切り替えなど、状態の変更や処理の実行を会話履歴に残します。画面の移動・閲覧は記録しません
- 手元の Mac の Claude Code に、調べものや文章作成などの作業を頼めます
- 現在地：ショートカットなどから送った場所を、会話で使えます

設定・会話履歴・リモコン・メモリ・アクション・スケジュールは、各管理画面の上部にあるボタンから開けます。会話相手の一覧は設定画面に表示します。メモリ・自作アクション・スケジュールの追加と編集は、一覧から開く専用画面で行います。

接続・再接続時に、開いている画面とサーバーが配信する画面のビルドIDを照合します。一致しなければ同じURLで自動更新します。編集中の未保存の内容は更新時に失われます。

## すぐに起動する

```sh
cp config.sample.yaml config.yaml
cp .env.sample .env  # OPENAI_API_KEY に OpenAI の API キーを書く
docker compose up --build
```

`http://localhost:5173` を開きます。
設定や外部サービスとの連携は、下の手順書を参照してください。

## 手順書

- [セットアップとローカル起動](docs/setup.md)：設定、起動、テスト、外部サービス連携の設定
- [本番環境へのデプロイ](docs/deploy.md)
- [agent-bridge](services/agent-bridge/README.md)：Claude Code・Codex 連携のために Mac で常駐させるブリッジ
- [tts-voicevox](services/tts-voicevox/README.md)・[tts-elevenlabs](services/tts-elevenlabs/README.md)：音声合成のアダプタ

設定の全項目と既定値は [config.sample.yaml](config.sample.yaml) にあります。

## ディレクトリ構成

| パス | 内容 |
|---|---|
| `cmd/smart-speaker` | サーバーの起動処理と HTTP API |
| `cmd/local-verify-realtime` | 外部 API を使わない確認用サーバー |
| `internal/` | 会話処理、ツール、状態管理 |
| `internal/features/<名前>` | 本体に組み込む機能 |
| `internal/plugin`、`internal/plugins/<名前>` | プラグインの受け口と各プラグイン |
| `web/` | ブラウザの画面（React） |
| `services/agent-bridge` | Claude Code・Codex 連携のブリッジ |
| `services/tts-voicevox`、`services/tts-elevenlabs` | 音声合成のアダプタ |
| `scripts/` | デプロイなどのスクリプト |

## コンポーネントとデータの流れ

### 音声の流れ

```mermaid
flowchart LR
    browser{{"ブラウザ<br/>web/"}}
    chat["wschat<br/>画面連携"]
    rtSession["realtime-session<br/>Realtime連携（セッションの管理）"]
    rtIn["realtime-transcription<br/>Realtime連携（音声入力・文字起こし）"]
    rtOut["realtime-response<br/>Realtime連携（応答生成）"]
    clock["conversationclock<br/>会話の時計（下の「会話」の図）"]
    flow["conversationflow<br/>会話の流れ（下の「会話」の図）"]
    openaiRealtime{{"OpenAI Realtime API<br/>wss://api.openai.com/v1/realtime"}}
    ttsAdapter{{"音声合成のアダプタ<br/>tts.providers の URL<br/>（tts-voicevox・tts-elevenlabs）"}}

    subgraph g0["音声入力"]
        peer["rtcpeer<br/>WebRTC接続"]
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
        wakeModeStore[("wakemode<br/>まどろみモード")]
        ttsSelectionStore[("tts.Selector<br/>使う音声合成（tts.json）")]
        displayStore[("display<br/>接続中の端末・会話する端末（メモリのみ）")]
    end

    generationFilter("generation.AttachFilter<br/>古い世代の応答を捨てるフック")
    holdFilter("playbackpause.AttachHold<br/>止めている間は受け取りを待たせるフック<br/>（世代のフックより先に効く）")

    browser ==>|"WebRTC<br/>マイク音声"| peer
    browser <==>|"WebSocket<br/>画面・WebRTC制御"| chat
    output ==>|"WebRTC<br/>応答音声"| browser
    rtSession <==>|"WebSocket<br/>会話セッションの接続・張り直し<br/>（rtSession・rtIn・rtOut で1本を共有）"| openaiRealtime
    rtIn <==>|"WebSocket<br/>音声入力・書き起こし（共有の接続）"| openaiRealtime
    rtOut <==>|"WebSocket<br/>応答生成（共有の接続）"| openaiRealtime
    chat -->|"EventRTCSignal<br/>WebRTC制御"| peer
    peer -->|"EventRTCSignal<br/>WebRTC制御"| chat
    peer -->|"EventRTCPeerAudioFrame<br/>マイク音声フレーム"| rtIn
    peer -->|"EventRTCPeerOutputSink<br/>端末の接続・切断（接続がなければセッションを閉じる）"| rtSession
    peer -->|"EventRTCPeerOutputSink<br/>音声送信先"| output
    rtOut -->|"EventResponseText<br/>応答テキスト"| segment
    segment -->|"EventTimelineItem<br/>発話項目<br/>EventAgentTimelineEnd<br/>応答終了"| ttsNode
    ttsNode -->|"EventPlayableSpeech<br/>合成音声<br/>EventAgentTimelineEnd<br/>応答終了"| frame
    frame -->|"EventAudioFrame<br/>音声フレーム"| pace
    pace -->|"EventAudioFrame<br/>音声フレーム"| output
    output -->|"EventAudioSent<br/>音声送信済み"| rtOut
    output -->|"EventAudioSent<br/>音声送信済み"| chat
    rtIn -->|"EventGenerationChanged<br/>応答世代の変更<br/>EventSpeechStart<br/>発話開始<br/>EventSpeechEnd<br/>発話終了"| chat
    flow -->|"EventGenerationChanged<br/>割り込みと判定して世代を進めた"| chat
    rtSession -->|"EventRealtimeStatus<br/>Realtime接続状態"| chat
    ttsNode <==>|"HTTP<br/>音声合成（テキスト → WAV）"| ttsAdapter
    generationStore -.->|"現在の世代"| generationFilter
    rtIn <-.->|"世代の更新・判定"| generationStore
    rtOut <-.->|"世代の更新・判定"| generationStore
    flow <-.->|"割り込みと判定したら世代を進める"| generationStore
    rtIn -.->|"話し始めで止める<br/>話し終わりから5秒で自動再開を予約"| pauseStore
    flow -.->|"判定・空の書き起こしで再開"| pauseStore
    pauseStore -.->|"止めているか"| holdFilter
    holdFilter -.->|"止めている間は待たせる<br/>（音声は前のキューにたまる）"| pace
    generationFilter -.->|"古い世代の破棄"| segment
    generationFilter -.->|"古い世代の破棄"| ttsNode
    generationFilter -.->|"古い世代の破棄"| frame
    generationFilter -.->|"古い世代の破棄"| pace
    generationFilter -.->|"古い世代の破棄"| output
    generationFilter -.->|"古い世代の破棄"| chat
    rtIn -.->|"まどろみ・半覚醒の参照"| wakeModeStore
    rtOut -.->|"リマインダーの発話時に半覚醒にする"| wakeModeStore
    rtSession -.->|"まどろみモードの切り替えで張り直す"| wakeModeStore
    clock -->|"DozeAction<br/>会話が途切れたら、まどろみに戻す"| wakeModeStore
    ttsSelectionStore -.->|"使う音声合成"| ttsNode
    browser <-.->|"参照・切替"| ttsSelectionStore
    chat <-.->|"端末の登録・一覧の配信・画面からの選択"| displayStore
    rtIn -.->|"会話する端末の音声だけ送る<br/>替わったら未確定の音声を捨てる"| displayStore
    output -.->|"会話する端末にだけ送る"| displayStore
```

### 会話

```mermaid
flowchart LR
    recorder["conversationrecorder<br/>会話の記録"]
    flow["conversationflow<br/>会話の流れ"]
    decision["decision<br/>振り分け"]
    clock["conversationclock<br/>会話の時計"]
    brain["brain<br/>頭脳AI"]
    openaiDecisions{{"OpenAI Decisions API<br/>https://api.openai.com/v1/decisions"}}
    openaiResponses{{"OpenAI Responses API<br/>https://api.openai.com/v1/responses"}}
    rtSession["realtime-session<br/>Realtime連携（セッションの管理）"]
    rtIn["realtime-transcription<br/>Realtime連携（音声入力・文字起こし）"]
    rtOut["realtime-response<br/>Realtime連携（応答生成）"]
    toolset["ツール<br/>（下の図）"]
    scheduler["schedule<br/>スケジュール"]
    runner("script.Runner<br/>スクリプト実行")
    memoryCreator("memory.CreatorHook<br/>古い会話のメモリ化")
    gateway["gateway<br/>グラフの外との境目"]
    locationAPI("【現在地】<br/>位置情報API<br/>POST /api/location")
    hub2Watcher("【SwitchBot】<br/>Hub 2 の監視<br/>起動時と1分おき")
    motionWebhook("【SwitchBot】<br/>人感センサーの Webhook<br/>POST webhook_url のパス")
    switchBot{{"SwitchBot API<br/>https://api.switch-bot.com"}}
    chat["wschat<br/>画面連携"]
    browser{{"ブラウザ<br/>web/"}}

    subgraph g0["ストア"]
        historyStore[("conversationhistory<br/>会話履歴")]
        memoryStore[("memory<br/>長期メモリ")]
        scheduleStore[("schedules<br/>スケジュール")]
    end

    memoryCreator <==>|"HTTPS<br/>メモリ抽出"| openaiResponses
    decision <==>|"HTTPS<br/>発話の振り分け"| openaiDecisions
    brain <==>|"HTTPS<br/>推論・ツール呼び出しの指示・組み込みの Web 検索"| openaiResponses
    rtIn -->|"EventConversationInput{ModelAlreadyKnows: true}<br/>ユーザーの発話（Realtime が会話の外の応答で書き起こしたもの）"| recorder
    rtOut -->|"EventConversationInput{ModelAlreadyKnows: true}<br/>モデルの発話・遮られた記録（割り込みと判定されたあとに足す）"| recorder
    brain -->|"EventConversationInput{ModelAlreadyKnows: true}<br/>ツールの記録・話す内容"| recorder
    recorder -->|"EventConversationInput<br/>保存した記録（すべて）"| flow
    flow -->|"EventDecisionRequest<br/>ユーザーの発話の判定依頼<br/>（話している途中で止めたかの印つき）"| decision
    decision -->|"EventDecision<br/>そのまま返す・頭脳AIに任せる・もう少し聞く・応答しない"| flow
    decision -->|"EventConversationActive<br/>相手にする発話があった"| clock
    rtIn -->|"EventConversationActive<br/>タップでの半覚醒・リマインダーからの話しかけ"| clock
    clock -->|"TalkAction<br/>会話のたびに最後の会話の時刻を知らせる<br/>（張り直すかは realtime-session が決める）"| rtSession
    rtSession -->|"EventConversationInput{ModelAlreadyKnows: true}<br/>セッション開始の目印（振り分けが今のセッションの範囲を知るため）"| recorder
    clock -->|"IdleAction<br/>会話が途切れたら、古い会話をメモリ化させる"| memoryCreator
    flow -->|"EventBrainRequest<br/>判定で任せた依頼<br/>応答を求める記録（ModelShouldRespond）への対応"| brain
    brain -->|"ツール呼び出し"| toolset
    rtIn -->|"EventUtteranceCommitted<br/>発話が確定した（書き起こしはまだ）"| flow
    flow -->|"EventResponseCandidates<br/>判定を待たずに、そのまま返す応答と一次応答の候補を作らせる"| rtOut
    rtOut -->|"EventResponseCandidate<br/>できあがった候補の文章"| flow
    flow -->|"EventGenerationChanged<br/>割り込みと判定して世代を進めた（遮られた記録を足させる）"| rtOut
    flow -->|"EventResponseRequest<br/>応答依頼（候補の文章・頭脳AIの本文と補足）<br/>※候補を作れなかったら、判定のあとに応答を作らせる<br/>※ターン中に届いたターンの外の依頼は、ターンが終わってから流す<br/><br/>EventConversationInput{}<br/>応答を求めない記録（参考情報）"| rtOut
    recorder -->|"EventConversationInput{Subscribable: true}<br/>購読可能な記録（trigger.source が一致するスケジュールを動かす）<br/>※会話に入れた記録はすべて流れ、購読可能なものだけを使う"| scheduler
    scheduler -->|"スケジュールのスクリプトを実行"| runner
    runner -->|"アクションの呼び出しと結果・スクリプトの失敗"| scheduler
    scheduler -->|"EventConversationInput{}<br/>スクリプトから呼んだアクションの記録・スクリプトの失敗<br/>EventConversationInput{ModelShouldRespond: true}<br/>remind の対応依頼（先行記録と同じ待機列）"| recorder
    toolset -->|"Deliver<br/>Claude Codeの通知<br/>publish_event のイベント<br/>会話からの remind の対応依頼"| gateway
    locationAPI -->|"Deliver<br/>居場所の変化"| gateway
    hub2Watcher <==>|"HTTPS<br/>温度・湿度・明るさの取得"| switchBot
    hub2Watcher -->|"Deliver<br/>温度・湿度・明るさの段階の変化"| gateway
    motionWebhook -->|"HTTPS<br/>送信先の登録（起動時、未登録なら）"| switchBot
    switchBot -->|"HTTPS（Tailscale Funnel 経由）<br/>機器の状態の変化"| motionWebhook
    motionWebhook -->|"Deliver<br/>人を検知した"| gateway
    gateway -->|"EventConversationInput{}<br/>会話への情報追加<br/>EventConversationInput{ModelShouldRespond: true}<br/>会話への応答依頼<br/>EventConversationInput{Subscribable: true}<br/>居場所・温度・湿度・明るさの変化・人の検知<br/>publish_event のイベント"| recorder
    memoryCreator -->|"Deliver<br/>メモリ化したことの通知"| gateway
    recorder -.->|"記録の保存"| historyStore
    memoryCreator <-.->|"大きくなりすぎた履歴から<br/>古い会話の読み出し<br/>メモリ化した記録の退避"| historyStore
    historyStore -.->|"判定に渡す今のセッションの会話"| decision
    historyStore -.->|"通常は未退避の履歴<br/>履歴取得ツールで指定範囲の記録・必要な添付画像"| brain
    memoryStore -.->|"推論に渡す長期メモリ"| brain
    memoryCreator <-.->|"保存済みメモリの参照<br/>抽出結果の追加、更新、削除"| memoryStore
    recorder -->|"EventConversationRecordAdded<br/>画面に出す記録の追加"| chat
    chat ==>|"WebSocket<br/>記録の追加<br/>（ユーザーの発話は吹き出し、それ以外はホワイトボード）"| browser
    scheduler <-.->|"期限の来たスケジュールの読み出し・次回時刻の保存"| scheduleStore
```

### アクションとツール

```mermaid
flowchart LR
    brain["brain<br/>頭脳AI"]
    scheduler["schedule<br/>スケジュール"]
    runner("script.Runner<br/>スクリプト実行")
    gateway["gateway<br/>グラフの外との境目"]
    historyTools["頭脳AI専用<br/>search-conversation-history<br/>read-conversation-image"]

    subgraph toolset["アクション"]
        claudeCodeTool["【Claude Code】<br/>ask_claude_code<br/>answer_claude_code_permission<br/>cancel_claude_code<br/>list_claude_code_sessions<br/>read_claude_code_session<br/>（agentbridge.Service）"]
        mcpTool["【MCP】<br/>&lt;サーバー名&gt;__&lt;ツール名&gt;<br/>config.yaml に登録したサーバーのツール"]
        switchBotTool["【SwitchBot】<br/>switchbot_execute_scene"]
        memoryTool["list_memories<br/>add_memory<br/>update_memory<br/>delete_memory<br/>長期メモリ"]
        wakeModeTool["get_wake_mode<br/>set_wake_mode<br/>まどろみモード"]
        ttsTool["get_tts<br/>set_tts<br/>読み上げ音声の選択"]
        themeTool["set_theme<br/>画面の色"]
        displayTool["list_display<br/>select_display<br/>会話する端末"]
        volumeTool["【再生音量】<br/>get_playback_volume<br/>set_playback_volume"]
        scheduleTool["register_schedule<br/>list_schedules<br/>update_schedule<br/>delete_schedule<br/>test_schedule<br/>スケジュール"]
        eventTool["publish_event<br/>会話へのイベント発行"]
        remindTool["remind<br/>頭脳AIへ対応を依頼<br/>スケジュールでは先行記録と同じ待機列"]
        actionTool["list_actions<br/>register_action<br/>update_action<br/>delete_action<br/>自作アクションの管理"]
        customAction["自作アクション<br/>同期JavaScriptの関数本体<br/>名前で別のアクションも呼べる"]
        navigationTool["navigate_screen<br/>画面切替"]
        whiteboardTool["set_whiteboard<br/>ホワイトボード表示"]
        locationTool["【現在地】<br/>get_current_location"]
    end


    agentBridge{{"agent-bridge<br/>Claude Code・Codex連携（Mac）"}}
    mcpRemote{{"リモートの MCP サーバー<br/>Streamable HTTP（url）"}}
    mcpLocal{{"ローカルの MCP サーバー<br/>stdio の子プロセス（command）"}}
    mcpAuthServer{{"MCP サーバーの認可サーバー<br/>OAuth"}}
    mcpTokenStore[("【MCP】<br/>mcp_oauth.json<br/>OAuth のトークン")]
    switchBot{{"SwitchBot API<br/>https://api.switch-bot.com"}}
    memoryStore[("memory<br/>長期メモリ")]
    historyStore[("conversationhistory<br/>会話履歴")]
    wakeModeStore[("wakemode<br/>まどろみモード")]
    ttsSelectionStore[("tts.Selector<br/>使う音声合成（tts.json）")]
    displayStore[("display<br/>接続中の端末・会話する端末（メモリのみ）")]
    themeStore[("theme<br/>画面の色（ライト・ダーク）")]
    volumeStore[("【再生音量】<br/>playbackvolume<br/>全端末の再生音量")]
    scheduleStore[("schedules<br/>スケジュール")]
    actionStore[("actions<br/>自作アクションの定義")]
    locationStore[("【現在地】<br/>userlocation<br/>ユーザーの居場所")]
    browser{{"ブラウザ<br/>web/"}}

    customAction <-.->|"定義の参照"| actionStore
    customAction -->|"Deliver（会話からの実行時）<br/>子アクションの実行記録"| gateway
    actionTool <-.->|"一覧・追加・編集・削除"| actionStore
    remindTool -->|"Deliver（会話からの実行時）<br/>頭脳AIへの対応依頼"| gateway

    brain -->|"公開されたアクションの呼び出し（Web 検索は Responses API 組み込みのものを使う）"| toolset
    scheduler -->|"スケジュールのスクリプトを実行"| runner
    runner -->|"スクリプトからのツール呼び出し"| toolset
    brain -->|"ユーザー本人からの依頼で必要なとき"| historyTools
    historyTools -.->|"日時で履歴を取得・指定した添付画像を参照"| historyStore

    claudeCodeTool <==>|"HTTP<br/>依頼・承認・取消・参照"| agentBridge
    agentBridge -->|"HTTP<br/>Claude Codeの通知"| claudeCodeTool
    claudeCodeTool -->|"Deliver<br/>Claude Codeの通知"| gateway
    eventTool -->|"Deliver<br/>イベントの記録と購読スケジュールの起動<br/>model_should_respond=true なら頭脳AIへ対応を依頼"| gateway
    mcpTool <==>|"HTTPS<br/>tools/list（起動時）・tools/call<br/>OAuth のサーバーにはアクセストークンを付ける"| mcpRemote
    mcpTool <==>|"stdio<br/>tools/list（起動時）・tools/call"| mcpLocal
    mcpTool <==>|"HTTPS<br/>トークンの更新"| mcpAuthServer
    mcpTool <-.->|"読み出し・更新後の保存"| mcpTokenStore
    switchBotTool <==>|"HTTPS<br/>シーン実行"| switchBot
    memoryTool <-.->|"一覧・追加・更新・削除"| memoryStore
    wakeModeTool <-.->|"参照・切替"| wakeModeStore
    ttsTool <-.->|"選択肢と現在値の取得・切替"| ttsSelectionStore
    displayTool <-.->|"参照・切替"| displayStore
    themeTool <-.->|"切替"| themeStore
    themeStore <==>|"WebSocket<br/>/ws/theme<br/>接続時・変更時の配信、画面からの変更"| browser
    volumeTool <-.->|"参照・切替"| volumeStore
    volumeStore <==>|"WebSocket<br/>/ws/playback-volume<br/>接続時・変更時の配信、画面からの変更"| browser
    scheduleTool <-.->|"登録・一覧・更新・削除"| scheduleStore
    locationTool -.->|"最後に受信した場所・更新日時の参照"| locationStore
    navigationTool ==>|"WebSocket<br/>/ws/chat の会話履歴の差分<br/>画面切替の依頼"| browser
    whiteboardTool ==>|"WebSocket<br/>会話履歴経由<br/>ホワイトボードの内容"| browser
```

過去の会話を読み返すツールは、ユーザー本人から直接依頼を受けた頭脳AIだけが使えます。外部の会話相手には公開せず、自作アクションやスケジュールのスクリプトからも直接呼び出せません。取得した本文や画像はツールの実行記録に残さず、その依頼の応答に使います。

| ツール | 引数と結果 |
| --- | --- |
| `search-conversation-history` | `start`・`end` に日付（`YYYY-MM-DD`）か日時（`YYYY-MM-DDTHH:MM`、秒も可）を指定。オフセットを指定する場合は RFC3339、省略時は日本時間。開始は含み、終了時刻は含まない。日付だけの終了はその日いっぱいを含む。退避分を含む会話を日時順で返す。 |
| `read-conversation-image` | 必要な添付画像のIDを `image_ids` に配列で指定する。同じ依頼の履歴取得で得たIDの画像だけを返す。 |

### 画面（web/）

```mermaid
flowchart LR
    subgraph app["App 画面をまたぐ状態"]
        voice["useVoiceSession<br/>音声接続"]
        wake["useWakeMode<br/>まどろみ設定"]
        theme["useTheme<br/>画面の色（html の data-theme）"]
        volume["usePlaybackVolume<br/>再生音量"]
        state[("sessionReducer<br/>会話の状態")]
    end
    subgraph io["React の外の音声接続"]
        session["createVoiceSession<br/>接続の管理"]
        socket["createSocket<br/>再接続する WebSocket"]
        peer["createPeer<br/>マイク・WebRTC"]
        player["createAudioPlayer<br/>再生・音量"]
    end
    subgraph screens["画面"]
        subgraph live["LiveScreen メイン画面"]
            whiteboard["Whiteboard<br/>ホワイトボード"]
            bubble["SpeechBubble<br/>吹き出し"]
        end
        subgraph settings["SettingsScreen 設定画面"]
            parts["状態表示・会話する端末・まどろみ・テーマ<br/>読み上げ音声・再生音量・MCP サーバー<br/>リモコン・メモリ・スケジュール・アクションへのボタン"]
        end
        pages["ほかの画面<br/>メモリ・スケジュール・アクション・リモコン"]
    end

    subgraph server["サーバー"]
        chat{{"wschat<br/>/ws/chat"}}
        rtc{{"rtcpeer・rtcout<br/>音声の送受信"}}
        wsWake{{"/ws/wake-mode<br/>まどろみ設定"}}
        wsTheme{{"/ws/theme<br/>画面の色"}}
        wsVolume{{"/ws/playback-volume<br/>再生音量"}}
        httpAPI{{"HTTP API<br/>/api/*"}}
        oauthMCP{{"/oauth/mcp/*<br/>MCP サーバーの認可"}}
    end

    voice -->|"VoiceSession<br/>接続・切断・音量・端末の選択と名前"| session
    session -->|"SessionEvent<br/>出来事"| voice
    session -->|"createPeer・stop<br/>開いたら作り、閉じたら止める"| peer
    session -->|"createAudioPlayer・close<br/>開いたら作り、閉じたら止める"| player
    session <-->|"SocketHandlers<br/>開いた・閉じた・メッセージ"| socket
    peer -->|"attach<br/>受信した音声"| player
    voice <-.->|"出来事を反映"| state
    state -.->|"SessionState<br/>表示する状態の参照"| live & settings
    wake -->|"WakeModeState<br/>まどろみの状態"| live & settings
    theme -->|"ThemeState<br/>ライト・ダークの切替"| settings
    volume -->|"PlaybackVolumeLevel<br/>再生音量の段階"| settings
    volume -->|"playbackVolumeGains<br/>再生音量の倍率"| voice

    socket <==>|"ServerMessage<br/>会話の記録・読み上げの進み・音声接続の取り決め<br/>displays・select_display・set_display_name<br/>端末の一覧・会話する端末の選択・この端末の名前<br/>（名前は cookie に保存し、接続時にも送る）"| chat
    peer <==>|"マイク音声・応答音声"| rtc
    wake <==>|"wake_mode・set_wake_mode<br/>まどろみ設定の配信・切替"| wsWake
    wake ==>|"requestJSON<br/>/api/wake-mode・/api/wake-mode/wake<br/>半覚醒にする"| httpAPI
    theme <==>|"theme・set_theme<br/>画面の色の配信・切替"| wsTheme
    volume <==>|"playback_volume・set_playback_volume<br/>再生音量の配信・変更"| wsVolume
    settings <==>|"requestJSON<br/>/api/tts・/api/mcp/servers"| httpAPI
    settings ==>|"location.href<br/>/oauth/mcp/start?server=…<br/>認可を始める（画面ごと移動し、終わると設定画面へ戻る）"| oauthMCP
    pages <==>|"requestJSON<br/>/api/memories・/api/schedules・/api/actions・/api/switchbot/scenes"| httpAPI
```

## 会話フロー

カレンダーで明日の予定を調べ、音声で返すまでの流れです。

1. ユーザーが「明日の予定を教えて」と話しかけます。
2. システムはカレンダーの確認が必要だと判断し、調べものや外部サービスの操作を担う「頭脳AI」に依頼します。
3. 頭脳AIが予定を調べている間に、ユーザーとの受け答えを担う「Realtime」が「ちょっと見てみるね」と話します。
4. 頭脳AIが、予定を伝える話し言葉の本文と、読み上げない補足を分けて作ります。
5. 本文は Realtime で言い換えずに、一次応答と同じ分割・音声合成・再生の処理でユーザーに伝えます。補足は後の短いやりとりのために会話AIへ渡します。

```mermaid
sequenceDiagram
    autonumber
    actor user as ユーザー（端末）
    participant rtin as realtime-transcription
    participant rtout as realtime-response
    participant rtapi as Realtime API
    participant recorder as conversationrecorder
    participant flow as conversationflow
    participant decision as decision
    participant dapi as Decisions API
    participant clock as conversationclock
    participant brain as brain
    participant rapi as Responses API
    participant cal as calendar__list_events<br/>（MCP のツール）
    participant speak as 読み上げ<br/>（segment・tts・output）

    user->>rtin: マイク音声（WebRTC）<br/>ユーザーの声を届ける
    rtin->>rtapi: input_audio_buffer.append<br/>声を Realtime に聞かせる
    rtapi-->>rtin: speech_started<br/>話し始めたので、読み上げを一時停止する（相槌かもしれないので、世代は進めない）
    rtapi-->>rtin: input_audio_buffer.committed<br/>話し終えたので、発話を会話に確定した
    rtin->>rtapi: response.create（conversation: none）<br/>会話に残さない応答で、最後の発話を書き起こさせる
    rtin->>flow: EventUtteranceCommitted<br/>発話が確定したことを知らせる

    par 同時に進む①：応答の候補を先に作る
        flow->>rtout: EventResponseCandidates<br/>判定を待たずに、そのまま返す応答と一次応答の候補を作らせる
        rtout->>rtapi: system の item（日時）＋ response.create（conversation: none）×2<br/>会話に残さない応答で候補を作らせる。一次応答には instructions で「答えを用意中」を渡す
        rtapi-->>rtout: response.done ×2<br/>候補の文章（一次応答は「ちょっと見てみるね」）
        rtout->>flow: EventResponseCandidate ×2<br/>できあがった候補の文章を返す
    and 同時に進む②：書き起こしと振り分け
        rtapi-->>rtin: response.done<br/>書き起こした文「明日の予定を教えて」
        rtin->>recorder: EventConversationInput<br/>ユーザーの発話を履歴に保存させる
        recorder->>flow: EventConversationInput<br/>保存した発話を渡し、応答のターンを始めさせる
        flow->>decision: EventDecisionRequest<br/>求められた行為で、短いやりとりか情報回答・説明・操作かを判定させる
        decision->>dapi: 今のセッションの会話<br/>返す・任せる・待つ・応答しないから選ばせる
        dapi-->>decision: delegate<br/>調べものが要るので頭脳AIに任せる
        decision->>clock: EventConversationActive<br/>相手にする発話なので、会話の時計を進める
        decision-->>flow: EventDecision<br/>判定の結果を返す
    end

    Note over flow: delegate なので世代を進め、止めていた読み上げと前のターンを捨てて、一時停止を解く<br/>（相槌で ignore・wait なら世代を進めず、止めた位置から再開する）

    par 同時に進む①：一次応答（頭脳AIの答えを待つ間に話す）
        flow->>rtout: EventResponseRequest（Text: 一次応答の候補）<br/>待たせないよう、先に作っておいた一次応答を話させる
        rtout->>rtapi: conversation.item.create<br/>候補を assistant の発話として会話に足す
        rtout->>speak: EventResponseText<br/>候補の文章を読み上げさせる
        speak->>user: 音声（WebRTC）<br/>一次応答を聞かせる
    and 同時に進む②：頭脳AI（答えを用意する）
        flow->>brain: EventBrainRequest<br/>答えを用意させる
        brain->>rapi: 未退避の履歴・長期メモリ・ツール定義<br/>何をすべきか考えさせる
        rapi-->>brain: function_call calendar__list_events<br/>予定を見る必要があると判断した
        brain->>cal: ツールの実行<br/>明日の予定を取得する
        cal-->>brain: 実行の結果<br/>予定の一覧
        brain->>recorder: EventConversationInput<br/>ツールを使ったことを保存させ、画面のホワイトボードにも出す
        brain->>rapi: function_call_output（previous_response_id で続ける）<br/>予定の一覧をもとに答えを考えさせる
        rapi-->>brain: 構造化レスポンス<br/>text: 読み上げる完成した文章、reference: 読み上げない補足
    end

    brain->>recorder: EventConversationInput<br/>用意した答えを履歴に保存させる
    recorder->>flow: EventConversationInput<br/>保存した答えを渡し、今のターンへの答えとして使わせる
    flow->>rtout: EventResponseRequest（Text・Reference）<br/>本文を直接読み上げ、補足を会話に入れる
    Note over flow: ターンを終える
    rtout->>rtapi: conversation.item.create<br/>本文と補足を会話に加える
    rtout->>speak: EventResponseText<br/>本文を言い換えず、一次応答と同じ処理で読み上げさせる
    speak->>user: 音声（WebRTC）<br/>答えを聞かせる
    rtout->>recorder: EventConversationInput<br/>読み上げ終えた区切りごとに、話した内容を保存させる
```
