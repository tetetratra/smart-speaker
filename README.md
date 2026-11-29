# smart-speaker

スマートフォンのブラウザを音声入力・音声再生の端末として使う、Web ベースのスマートスピーカーです。

ブラウザのマイク音声を WebRTC で Go サーバーへ送り、サーバーが OpenAI の Realtime API と会話します。
発話ごとに Decisions API で振り分け、ツールや判断が要る依頼は頭脳AI（Responses API）に任せて、その内容を Realtime が話し言葉にして伝えます。
返答のテキストは VOICEVOX（または ElevenLabs）で音声にして、WebRTC でブラウザへ返して再生します。

## 主な機能

- 音声での会話。話しはじめると、読み上げ中の返答を止めて聞き取ります
- ホワイトボード：調べた結果や補足を画面に書き出します
- 外部サービスの操作：Google Calendar の予定の確認・登録、SwitchBot での家電操作、Web 検索、設定ファイルに登録した MCP サーバーのツール
- 長期メモリ：会話から覚えておくことを抽出し、次の会話で使います。「覚えて」「忘れて」と頼むか、AIの提案に了承すると、その場で追加・変更・削除します（画面からも確認・編集できます）
- 予約ジョブ：「10分後に起こして」「平日8時に〜して」などと会話から登録できます
- 呼びかけ必須モード：「起きて」などの呼びかけで始まる発話だけに反応します
- 手元の Mac の Claude Code に、調べものや文章作成などの作業を頼めます
- 現在地：ショートカットなどから送った場所を、会話で使えます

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
- [agent-bridge](services/agent-bridge/README.md)：Claude Code 連携のために Mac で常駐させるブリッジ

設定の全項目と既定値は [config.sample.yaml](config.sample.yaml) にあります。

## ディレクトリ構成

| パス | 内容 |
|---|---|
| `cmd/smart-speaker` | サーバーの起動処理と部品をつなぐ配線、読み上げ音声の選択などの HTTP API |
| `cmd/local-verify-realtime` | 外部 API を使わずに動かす確認用のサーバー |
| `internal/` | 会話処理（`components/realtime`・`conversationflow`・`decision`・`brain` など）、ツールの登録と実行（`tools/`）、会話の状態の保存（`states/`） |
| `internal/features/<名前>` | 本体に組み込む機能（長期メモリ・呼びかけ・予約ジョブ・ホワイトボード）。ストア・ツール・HTTP など 1 つの機能の部品を 1 つのディレクトリにまとめ、`cmd/smart-speaker` が直接つなぐ |
| `internal/plugin`、`internal/plugins/<名前>` | プラグインの受け口と、各プラグイン（config で有効にし、Plugin interface だけで本体とつながる機能） |
| `web/` | ブラウザの画面（React）。`web/src` を、画面の切り替えと配線（`app/`）、本体の機能（`features/<名前>`）、任意機能（`plugins/<名前>`）、機能に依存しない土台（`shared/`）に分ける。依存は `app/` → `features/`・`plugins/` → `shared/` の一方向にする |
| `services/local-stt` | 呼びかけ判定に使うローカルの文字起こし（faster-whisper） |
| `services/agent-bridge` | Claude Code 連携のブリッジ |
| `scripts/` | デプロイなどのスクリプト |

## コンポーネントとデータの流れ

細い実線はイベントと、gateway とグラフの外との受け渡し（Deliver）、太線は外部との通信、点線はストアの読み書きを表します。
名前の上の【】は、その部品が属するプラグインです。

### 音声の流れ

```mermaid
flowchart LR
    browser{{"ブラウザ<br/>web/"}}
    chat["wschat<br/>画面連携"]
    localStt{{"local-stt<br/>ローカル文字起こし"}}
    rtIn["realtime-transcription<br/>Realtime連携（音声入力・文字起こし）"]
    rtOut["realtime-response<br/>Realtime連携（応答生成）"]
    openaiRealtime{{"OpenAI Realtime API<br/>wss://api.openai.com/v1/realtime"}}
    elevenLabs{{"ElevenLabs API<br/>https://api.elevenlabs.io"}}
    voicevox{{"VOICEVOX<br/>http://voicevox:50021"}}

    subgraph g0["音声入力"]
        peer["rtcpeer<br/>WebRTC接続"]
        wake["wakegate<br/>呼びかけ判定"]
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
        wakeModeStore[("wakemode<br/>呼びかけモード")]
        ttsSelectionStore[("tts.Selector<br/>使う音声合成")]
    end

    browser ==>|"WebRTC<br/>マイク音声"| peer
    browser <==>|"WebSocket<br/>画面・WebRTC制御"| chat
    output ==>|"WebRTC<br/>応答音声"| browser
    wake <==>|"HTTP<br/>文字起こし"| localStt
    rtIn <==>|"WebSocket<br/>会話セッション（rtIn と rtOut で1本を共有）"| openaiRealtime
    rtOut <==>|"WebSocket<br/>会話セッション（共有）"| openaiRealtime
    chat -->|"EventRTCSignal<br/>WebRTC制御"| peer
    peer -->|"EventRTCSignal<br/>WebRTC制御"| chat
    peer -->|"EventRTCPeerAudioFrame<br/>マイク音声フレーム<br/>EventRTCPeerOutputSink<br/>音声送信先"| wake
    peer -->|"EventRTCPeerOutputSink<br/>音声送信先"| output
    wake -->|"EventRTCPeerAudioFrame<br/>マイク音声フレーム<br/>EventRTCPeerOutputSink<br/>音声送信先<br/>EventLocalWakeUtterance<br/>呼びかけ判定済み発話"| rtIn
    wake -->|"EventWakeTranscription<br/>呼びかけ文字起こし結果"| chat
    rtOut -->|"EventResponseText<br/>応答テキスト"| segment
    segment -->|"EventTimelineItem<br/>発話項目<br/>EventAgentTimelineEnd<br/>応答終了"| ttsNode
    ttsNode -->|"EventPlayableSpeech<br/>合成音声<br/>EventAgentTimelineEnd<br/>応答終了"| frame
    frame -->|"EventAudioFrame<br/>音声フレーム"| pace
    pace -->|"EventAudioFrame<br/>音声フレーム"| output
    output -->|"EventAudioSent<br/>音声送信済み"| rtOut
    output -->|"EventAudioSent<br/>音声送信済み"| chat
    rtIn -->|"EventGenerationChanged<br/>応答世代の変更<br/>EventSpeechStart<br/>発話開始<br/>EventSpeechEnd<br/>発話終了<br/>EventRealtimeStatus<br/>Realtime接続状態<br/>SessionReset<br/>セッションリセット"| chat
    ttsNode <==>|"HTTPS<br/>音声合成"| elevenLabs
    ttsNode <==>|"HTTP<br/>音声合成"| voicevox
    rtIn <-.->|"世代の更新・判定"| generationStore
    rtOut <-.->|"世代の更新・判定"| generationStore
    generationStore -.->|"古い世代の破棄"| segment
    generationStore -.->|"古い世代の破棄"| ttsNode
    generationStore -.->|"古い世代の破棄"| frame
    generationStore -.->|"古い世代の破棄"| pace
    generationStore -.->|"古い世代の破棄"| output
    generationStore -.->|"古い世代の破棄"| chat
    wake <-.->|"呼びかけ判定"| wakeModeStore
    rtIn <-.->|"状態の参照、会話中の延長"| wakeModeStore
    ttsSelectionStore -.->|"使う音声合成"| ttsNode
    browser <-.->|"参照・切替"| ttsSelectionStore
```

### 会話

ユーザーの発話ごとに、会話の流れ（conversationflow）が振り分け（decision）を頼み、その判定で、Realtime がそのまま返すか、頭脳AI（brain）に任せるかを決めます。
記録はすべて記録係（conversationrecorder）が保存してから会話の流れへ渡すので、振り分けと頭脳AIが読む履歴には、今回の発話や頭脳AIの話す内容が入っています。

```mermaid
flowchart LR
    recorder["conversationrecorder<br/>会話の記録"]
    flow["conversationflow<br/>会話の流れ"]
    decision["decision<br/>振り分け"]
    brain["brain<br/>頭脳AI"]
    openaiDecisions{{"OpenAI Decisions API<br/>https://api.openai.com/v1/decisions"}}
    openaiResponses{{"OpenAI Responses API<br/>https://api.openai.com/v1/responses"}}
    rtIn["realtime-transcription<br/>Realtime連携（音声入力・文字起こし）"]
    rtOut["realtime-response<br/>Realtime連携（応答生成）"]
    toolset["ツール<br/>（下の図）"]
    scheduler["automation<br/>予約ジョブ"]
    runner("script.Runner<br/>スクリプト実行")
    memoryCreator("memory.CreatorHook<br/>古い会話のメモリ化")
    gateway["gateway<br/>グラフの外との境目"]
    locationAPI("【現在地】<br/>位置情報API<br/>POST /api/location")
    hub2Watcher("【SwitchBot】<br/>Hub 2 の監視<br/>起動時と1分おき")
    switchBot{{"SwitchBot API<br/>https://api.switch-bot.com"}}
    chat["wschat<br/>画面連携"]
    browser{{"ブラウザ<br/>web/"}}

    subgraph g0["ストア"]
        historyStore[("conversationhistory<br/>会話履歴")]
        memoryStore[("memory<br/>長期メモリ")]
        automationStore[("automations<br/>予約ジョブ")]
    end

    memoryCreator <==>|"HTTPS<br/>メモリ抽出"| openaiResponses
    decision <==>|"HTTPS<br/>発話の振り分け"| openaiDecisions
    brain <==>|"HTTPS<br/>推論・ツール呼び出しの指示・組み込みの Web 検索"| openaiResponses
    rtIn -->|"EventConversationInput{ModelAlreadyKnows: true}<br/>ユーザーの発話（Realtime が会話の外の応答で書き起こしたもの。ローカルの呼びかけ判定を通った発話も）"| recorder
    rtOut -->|"EventConversationInput{ModelAlreadyKnows: true}<br/>モデルの発話・遮られた記録<br/><br/>EventConversationIdle<br/>無操作の継続<br/>EventConversationRecordsUsed<br/>参照済みの外部記録"| recorder
    brain -->|"EventConversationInput{ModelAlreadyKnows: true}<br/>ツールの記録・話す内容"| recorder
    recorder -->|"EventConversationInput<br/>保存した記録（すべて）"| flow
    flow -->|"EventDecisionRequest<br/>ユーザーの発話の判定依頼"| decision
    decision -->|"EventDecision<br/>そのまま返す・頭脳AIに任せる・もう少し聞く・応答しない"| flow
    flow -->|"EventBrainRequest<br/>判定で任せた依頼<br/>応答を求める記録（ModelShouldRespond）への対応"| brain
    brain -->|"ツール呼び出し"| toolset
    flow -->|"EventResponseRequest<br/>応答依頼（一次応答・頭脳AIの話す内容・そのまま返す）<br/>※ターン中に届いたターンの外の依頼は、ターンが終わってから流す<br/><br/>EventConversationInput{}<br/>応答を求めない記録（参考情報）"| rtOut
    recorder -->|"EventConversationInput{Subscribable: true}<br/>購読可能な記録（schedule.source が一致するジョブを動かす）<br/>※会話に入れた記録はすべて流れ、購読可能なものだけを使う"| scheduler
    scheduler -->|"ジョブのスクリプトを実行"| runner
    runner -->|"remind・ツールの呼び出しと結果・スクリプトの失敗"| scheduler
    scheduler -->|"EventConversationInput{ModelShouldRespond: true}<br/>remind<br/>EventConversationInput{}<br/>スクリプトから呼んだツールの記録・スクリプトの失敗"| recorder
    toolset -->|"Deliver<br/>Claude Codeの通知"| gateway
    locationAPI -->|"Deliver<br/>居場所の変化"| gateway
    hub2Watcher <==>|"HTTPS<br/>温度・湿度・明るさの取得"| switchBot
    hub2Watcher -->|"Deliver<br/>温度・湿度・明るさの段階の変化"| gateway
    gateway -->|"EventConversationInput{}<br/>会話への情報追加<br/>EventConversationInput{ModelShouldRespond: true}<br/>会話への応答依頼<br/>EventConversationInput{Subscribable: true}<br/>居場所・温度・湿度・明るさの変化"| recorder
    recorder -->|"OnIdle<br/>無操作が続いたときに呼び出し<br/>未使用の外部記録は対象から除外"| memoryCreator
    memoryCreator -->|"Deliver<br/>メモリ化したことの通知"| gateway
    recorder -.->|"記録の保存"| historyStore
    memoryCreator <-.->|"時間がたった古い会話や<br/>大きくなりすぎた履歴の読み出し<br/>メモリ化した記録の削除"| historyStore
    historyStore -.->|"判定に渡す今のセッションの会話"| decision
    historyStore -.->|"推論に渡す全履歴"| brain
    memoryStore -.->|"推論に渡す長期メモリ"| brain
    memoryCreator <-.->|"保存済みメモリの参照<br/>抽出結果の追加、更新、削除"| memoryStore
    recorder -->|"EventConversationRecordAdded<br/>画面に出す記録の追加"| chat
    chat ==>|"WebSocket<br/>記録の追加<br/>（ユーザーの発話は吹き出し、それ以外はホワイトボード）"| browser
    scheduler <-.->|"期限の来た予約の読み出し・次回時刻の保存"| automationStore
```

### ツール

```mermaid
flowchart LR
    brain["brain<br/>頭脳AI"]
    scheduler["automation<br/>予約ジョブ"]
    runner("script.Runner<br/>スクリプト実行")
    gateway["gateway<br/>グラフの外との境目"]

    subgraph toolset["ツール"]
        claudeCodeTool["【Claude Code】<br/>ask_claude_code<br/>answer_claude_code_permission<br/>cancel_claude_code<br/>list_claude_code_sessions<br/>read_claude_code_session<br/>（agentbridge.Service）"]
        calendarTool["【Googleカレンダー】<br/>google_calendar_list<br/>google_calendar_create<br/>google_calendar_update"]
        mcpTool["【MCP】<br/>&lt;サーバー名&gt;__&lt;ツール名&gt;<br/>config.yaml に登録したサーバーのツール"]
        switchBotTool["【SwitchBot】<br/>switchbot_execute_scene"]
        memoryTool["list_memories<br/>add_memory<br/>update_memory<br/>delete_memory<br/>長期メモリ"]
        wakeModeTool["get_wake_mode<br/>set_wake_mode<br/>呼びかけモード"]
        volumeTool["【再生音量】<br/>set_playback_volume"]
        automationTool["register_job<br/>list_jobs<br/>update_job<br/>delete_job<br/>予約"]
        whiteboardTool["set_whiteboard<br/>ホワイトボード表示"]
        locationTool["【現在地】<br/>get_current_location"]
    end


    agentBridge{{"agent-bridge<br/>Claude Code連携（Mac）"}}
    googleCalendar{{"Google Calendar API<br/>https://www.googleapis.com/calendar/v3"}}
    googleOAuth{{"Google OAuth<br/>カレンダーの認可"}}
    googleTokenStore[("【Googleカレンダー】<br/>google_oauth_token.json<br/>Googleの認証トークン")]
    mcpRemote{{"リモートの MCP サーバー<br/>Streamable HTTP（url）"}}
    mcpLocal{{"ローカルの MCP サーバー<br/>stdio の子プロセス（command）"}}
    mcpAuthServer{{"MCP サーバーの認可サーバー<br/>OAuth"}}
    mcpTokenStore[("【MCP】<br/>mcp_oauth.json<br/>OAuth のトークン")]
    switchBot{{"SwitchBot API<br/>https://api.switch-bot.com"}}
    memoryStore[("memory<br/>長期メモリ")]
    wakeModeStore[("wakemode<br/>呼びかけモード")]
    volumeStore[("【再生音量】<br/>playbackvolume<br/>全端末の再生音量（メモリのみ）")]
    automationStore[("automations<br/>予約ジョブ")]
    locationStore[("【現在地】<br/>userlocation<br/>ユーザーの居場所")]
    browser{{"ブラウザ<br/>web/"}}

    brain -->|"ツール呼び出し（Web 検索は Responses API 組み込みのものを使う）"| toolset
    scheduler -->|"ジョブのスクリプトを実行"| runner
    runner -->|"スクリプトからのツール呼び出し"| toolset

    claudeCodeTool <==>|"HTTP<br/>依頼・承認・取消・参照"| agentBridge
    agentBridge -->|"HTTP<br/>Claude Codeの通知"| claudeCodeTool
    claudeCodeTool -->|"Deliver<br/>Claude Codeの通知"| gateway
    calendarTool <==>|"HTTPS<br/>予定の参照・作成・更新"| googleCalendar
    calendarTool <-.->|"読み出し・更新後の保存"| googleTokenStore
    calendarTool <==>|"HTTPS<br/>トークンの更新"| googleOAuth
    mcpTool <==>|"HTTPS<br/>tools/list（起動時）・tools/call<br/>OAuth のサーバーにはアクセストークンを付ける"| mcpRemote
    mcpTool <==>|"stdio<br/>tools/list（起動時）・tools/call"| mcpLocal
    mcpTool <==>|"HTTPS<br/>トークンの更新"| mcpAuthServer
    mcpTool <-.->|"読み出し・更新後の保存"| mcpTokenStore
    switchBotTool <==>|"HTTPS<br/>シーン実行"| switchBot
    memoryTool <-.->|"一覧・追加・更新・削除"| memoryStore
    wakeModeTool <-.->|"参照・切替"| wakeModeStore
    volumeTool <-.->|"切替"| volumeStore
    volumeStore <==>|"WebSocket<br/>/ws/playback-volume<br/>接続時・変更時の配信、画面からの変更"| browser
    automationTool <-.->|"登録・一覧・更新・削除"| automationStore
    locationTool -.->|"最後に受信した場所・更新日時の参照"| locationStore
    whiteboardTool ==>|"WebSocket<br/>会話履歴経由<br/>ホワイトボードの内容"| browser
```

### 画面（web/）

画面の部品と、サーバーとのやり取りです。画面が使うサーバーの API は、この図にまとめています。
細い実線は値の受け渡し、太線はサーバーとの通信、点線は会話の状態の読み書きを表します。
矢印のラベルは、1行目に関数名・型名・API のパス・メッセージの種類を、その下に説明を書きます。

```mermaid
flowchart LR
    subgraph app["App 画面をまたぐ状態"]
        voice["useVoiceSession<br/>音声接続"]
        wake["useWakeMode<br/>呼びかけ設定"]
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
            parts["状態表示・呼びかけ・読み上げ音声<br/>再生音量・MCP サーバー"]
        end
        pages["ほかの画面<br/>メモリ・予約・リモコン・ログ"]
    end

    subgraph server["サーバー"]
        chat{{"wschat<br/>/ws/chat"}}
        rtc{{"rtcpeer・rtcout<br/>音声の送受信"}}
        wsWake{{"/ws/wake-mode<br/>呼びかけ設定"}}
        wsVolume{{"/ws/playback-volume<br/>再生音量"}}
        httpAPI{{"HTTP API<br/>/api/*"}}
        oauthMCP{{"/oauth/mcp/*<br/>MCP サーバーの認可"}}
    end

    voice -->|"VoiceSession<br/>接続・切断・音量"| session
    session -->|"SessionEvent<br/>出来事"| voice
    session -->|"createPeer・stop<br/>開いたら作り、閉じたら止める"| peer
    session -->|"createAudioPlayer・close<br/>開いたら作り、閉じたら止める"| player
    session <-->|"SocketHandlers<br/>開いた・閉じた・メッセージ"| socket
    peer -->|"attach<br/>受信した音声"| player
    voice <-.->|"出来事を反映"| state
    state -.->|"SessionState<br/>表示する状態の参照"| live & settings
    wake -->|"WakeModeState<br/>呼びかけの状態"| live & settings
    volume -->|"PlaybackVolumeLevel<br/>再生音量の段階"| settings
    volume -->|"playbackVolumeGains<br/>再生音量の倍率"| voice

    socket <==>|"ServerMessage<br/>会話の記録・読み上げの進み・音声接続の取り決め"| chat
    peer <==>|"マイク音声・応答音声"| rtc
    wake <==>|"wake_mode・set_wake_mode<br/>呼びかけ設定の配信・切替"| wsWake
    wake ==>|"requestJSON<br/>/api/wake-mode・/api/wake-mode/wake<br/>呼びかけ中にする"| httpAPI
    volume <==>|"playback_volume・set_playback_volume<br/>再生音量の配信・変更"| wsVolume
    settings <==>|"requestJSON<br/>/api/tts・/api/mcp/servers"| httpAPI
    settings ==>|"location.href<br/>/oauth/mcp/start?server=…<br/>認可を始める（画面ごと移動し、終わると設定画面へ戻る）"| oauthMCP
    pages <==>|"requestJSON<br/>/api/memories・/api/jobs・/api/switchbot/scenes"| httpAPI
```

## 会話フロー

「明日の予定を教えて」とユーザーが聞いてから、答えを読み上げるまでの流れです。
振り分けで頭脳AIに任せると判定された場合で、Realtime がまず一次応答を話し、頭脳AIがカレンダーを見て用意した内容を、あとから Realtime が話し言葉にして伝えます。
realtime-transcription（音声入力と書き起こし）と realtime-response（応答の生成）は、Realtime API との1本の接続を共有しています。
矢印には、上の行に送るもの（イベント名など）を、下の行にその意味を書いています。囲みの「同時に進む」は、①と②が並行して進むことを表します。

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
    participant brain as brain
    participant rapi as Responses API
    participant cal as google_calendar_list
    participant speak as 読み上げ<br/>（segment・tts・output）

    user->>rtin: マイク音声（WebRTC）<br/>ユーザーの声を届ける
    rtin->>rtapi: input_audio_buffer.append<br/>声を Realtime に聞かせる
    rtapi-->>rtin: speech_started<br/>話し始めたので、世代を進めて読み上げ中の応答を止める
    rtapi-->>rtin: input_audio_buffer.committed<br/>話し終えたので、発話を会話に確定した
    rtin->>rtapi: response.create（conversation: none）<br/>会話に残さない応答で、最後の発話を書き起こさせる
    rtapi-->>rtin: response.done<br/>書き起こした文「明日の予定を教えて」
    rtin->>recorder: EventConversationInput<br/>ユーザーの発話を履歴に保存させる
    recorder->>flow: EventConversationInput<br/>保存した発話を渡し、応答のターンを始めさせる
    flow->>decision: EventDecisionRequest<br/>Realtime だけで答えられるかを判定させる
    decision->>dapi: 今のセッションの会話<br/>返す・任せる・待つ・応答しないから選ばせる
    dapi-->>decision: delegate<br/>調べものが要るので頭脳AIに任せる
    decision-->>flow: EventDecision<br/>判定の結果を返す

    par 同時に進む①：一次応答（頭脳AIの答えを待つ間に話す）
        flow->>rtout: EventResponseRequest（答えを用意中。）<br/>待たせないよう、先に一次応答を話させる
        rtout->>rtapi: system の item ＋ response.create<br/>指示を会話に足して応答させる
        rtapi-->>rtout: 応答の文章<br/>「ちょっと見てみるね」
        rtout->>speak: EventResponseText<br/>応答の文章を読み上げさせる
        speak->>user: 音声（WebRTC）<br/>一次応答を聞かせる
    and 同時に進む②：頭脳AI（答えを用意する）
        flow->>brain: EventBrainRequest<br/>答えを用意させる
        brain->>rapi: 全履歴・長期メモリ・ツール定義<br/>何をすべきか考えさせる
        rapi-->>brain: function_call google_calendar_list<br/>予定を見る必要があると判断した
        brain->>cal: ツールの実行<br/>明日の予定を取得する
        cal-->>brain: 実行の結果<br/>予定の一覧
        brain->>recorder: EventConversationInput<br/>ツールを使ったことを保存させ、画面のホワイトボードにも出す
        brain->>rapi: function_call_output（previous_response_id で続ける）<br/>予定の一覧をもとに答えを考えさせる
        rapi-->>brain: 出力の文章<br/>話す内容の要点と、聞き返されたときの参考
    end

    brain->>recorder: EventConversationInput<br/>用意した答えを履歴に保存させる
    recorder->>flow: EventConversationInput<br/>保存した答えを渡し、今のターンへの答えとして使わせる
    flow->>rtout: EventResponseRequest<br/>用意した答えを話させる
    Note over flow: ターンを終える
    rtout->>rtapi: system の item ＋ response.create<br/>一次応答の生成が終わってから、答えを話す応答を始めさせる
    rtapi-->>rtout: 応答の文章<br/>要点を、会話の流れに合わせて話し言葉に言い直した文
    rtout->>speak: EventResponseText<br/>応答の文章を読み上げさせる
    speak->>user: 音声（WebRTC）<br/>答えを聞かせる
    rtout->>recorder: EventConversationInput<br/>読み上げ終えた区切りごとに、話した内容を保存させる
```
