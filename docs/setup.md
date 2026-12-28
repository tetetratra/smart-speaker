# セットアップとローカル起動

> [!NOTE]
> このファイルは、手元で動かせるようにするための手順（必要なもの・設定ファイルの置き方・起動・テスト・外部サービス側でやる準備）だけを書きます。
> 設定項目の説明や既定値は [config.sample.yaml](../config.sample.yaml)、環境変数の一覧は [.env.sample](../.env.sample)、本番の運用は [deploy.md](deploy.md) に書き、アプリの動きの説明はここに書きません。

## 必要なもの

- Docker（Docker Compose）
- Docker を使わずに動かす・テストする場合は、次のものも必要です
  - Go 1.25 以降
  - Node.js 22.6 以降（`npm test` が `--experimental-strip-types` を使うため）
  - libopus・libopusfile・pkg-config（音声の変換で cgo から使います。macOS なら `brew install opus opusfile pkgconf`）
- OpenAI の API キー

## 設定

設定は、シークレットを環境変数で、それ以外を `config.yaml` で渡します。

```sh
cp config.sample.yaml config.yaml
cp .env.sample .env
```

`config.yaml` には変えたい項目だけを書きます。全項目と既定値は [config.sample.yaml](../config.sample.yaml) を参照してください。

- リポジトリ直下の `config.yaml` を読みます。環境変数 `SMART_SPEAKER_CONFIG` で別の場所も指定できます。
- 項目が無い場合は、既定値を使います。ただし `tts.providers`（読み上げに使うアダプタ）は既定値が無いため必須で、`config.yaml` が無いと起動できません。
- `config.yaml` は Git の管理外です。
- 音声の文字起こしモデルは `openai.realtime.transcription_model`、判断AIのモデルは `openai.decisions.model` で設定します。省略すると専用文字起こしと判断の標準モデルを使います。最初の起動で定型応答50種類と頭脳AIへの委譲時の一次応答100種類それぞれに短い言い回しを3種類（計450文）生成し、メモリの保存先と同じディレクトリに `decision-phrases.json` を保存します。

シークレットは、リポジトリ直下の `.env`（Git 管理外のファイル）に `名前=値` の形で書きます。項目は [.env.sample](../.env.sample) を参照してください。
必須は `OPENAI_API_KEY` だけで、ほかは使う機能に応じて設定します。

- `docker compose` が `.env` を読み、書いた変数をすべてサーバーのコンテナに渡します。
- 新しい変数（`config.yaml` の `${...}` で参照する MCP サーバーのシークレットなど）を足すときも、`.env` に書くだけで済みます。
- Docker を使わずに `go run` で動かす場合や、Mac で agent-bridge を動かす場合は、シェルの環境変数として値が要ります。リポジトリ直下の `.envrc`（direnv で読む、Git 管理外のファイル）に `dotenv` と書くと、`.env` を読み込めます。

## 起動

```sh
docker compose up --build
```

`http://localhost:5173/app` を開きます（マイクの許可が必要です）。
ルート `/` はアプリ画面へリダイレクトします。アプリ画面（`/app`）へ移動すると音声会話がON、チャット画面（`/chat`）へ移動するとOFFになります。設定などの画面では直前の状態を維持します。設定画面の端末設定から音声会話を手動で切り替えることもできます。手動変更はブラウザに保存し、画面移動による自動切替は同じタブだけに作用します。音声をOFFにしても画面の接続や、許可済みのカメラ・画面キャプチャは維持します。
`docker compose up` は `docker-compose.override.yml` も自動で読むため、サーバーは `go run` で、画面は Vite の開発サーバーで動きます。音声合成のアダプタ（VOICEVOX・ElevenLabs）も一緒に起動します。

スマートフォンなど別の端末から開く場合は、`config.yaml` の `rtc.ice_advertise_ips` に開発 PC の LAN IP を書きます。

## テスト

```sh
npm ci
npm test
npm run build
go test -race ./...
```

`npm run build` は画面のJavaScriptと `web/dist/build-info.json` に同じビルドIDを書き込みます。ビルド済みの画面を配信する場合は、両方を同じビルドの成果物として配置してください。Viteの開発サーバーで開いた画面は、自動リロードの対象外です。

## 外部 API を使わないローカル確認

偽の Realtime API・Decisions API・Responses API と音声合成のアダプタにつないで、アプリを起動します。本物の API キーや家電の操作は使いません。

```sh
npm ci
npm run build
go run ./cmd/local-verify-realtime
```

`http://127.0.0.1:18081/app` を開いて音声接続します。文字・画像を投稿する場合は `http://127.0.0.1:18081/chat` を開きます。
別のターミナルから発話を送れます。音が鳴っている間に 2 つ目を送ると、割り込みを再現できます。

```sh
curl -X POST http://127.0.0.1:18082/debug/utterance -d '{"text":"最初の会話"}'
curl -X POST http://127.0.0.1:18082/debug/utterance -d '{"text":"割り込み後の会話"}'
```

「ホワイトボード:」で始まる発話を送ると、振り分けで頭脳AIに任され、頭脳AIがツール（`set_whiteboard`）を呼んでから答えを返します。頭脳AIとツールの経路を確かめるときに使います。

```sh
curl -X POST http://127.0.0.1:18082/debug/utterance -d '{"text":"ホワイトボード:今日の予定"}'
```

## 外部サービス連携の設定

### MCP サーバー

`config.yaml` の `plugins.mcp.servers` に MCP サーバーを書くと、そのツールを会話から使えます（書き方は `config.sample.yaml`）。
設定はサーバーの再起動で反映します。

- リモート（`url`）: Streamable HTTP の MCP サーバーにつなぎます。固定のトークンは `headers` に `${環境変数}` で書きます。
- ローカル（`command`）: stdio の MCP サーバーを子プロセスとして起動します。本番で使う場合は、[デプロイ](deploy.md#外部サービスの認可と準備)を参照してください。

OAuth が要るリモートの MCP サーバーは、`oauth:` を書いて次の手順で認可します。サーバーは MCP 標準の保護リソースのメタデータ（`/.well-known/oauth-protected-resource`）を公開している必要があります。

1. `plugins.mcp.redirect_url` に、画面を開いている HTTPS の住所のコールバック URL（`https://<ドメイン>/oauth/mcp/callback`）を書きます。独自のドメインでも、`tailscale serve` の `https://<マシン名>.<tailnet名>.ts.net` でも構いません。
2. 動的クライアント登録に対応していないサーバー（Google など）は、提供元で OAuth クライアントを作って `oauth.client_id`・`oauth.client_secret` に書き、リダイレクト URI に 1 の URL を登録します。
3. 画面の「設定」を開き、未認可のサーバーの「認可する」を押します。提供元の画面で許可すると、ツールを読み込んでから設定画面へ戻ります。
   サーバーを再起動しなくても、そのまま会話からツールを使えます。読み込めなかったときは、設定画面に理由が出ます。

### SwitchBot

SwitchBot アプリでトークンとシークレットを発行し、`SWITCHBOT_TOKEN` と `SWITCHBOT_SECRET` を設定します。

シーンは `switchbot_list_scenes` と `switchbot_execute_scene` の実行時に SwitchBot から取得します。シーンを追加・変更してもサーバーの再起動は不要です。頭脳AIはシーン名を指定する内蔵ツールと、シーンごとの自作アクションの両方を利用できます。

リモコンの代わりにアクション一覧からシーンを実行する場合は、次の自作アクションとスケジュールを登録します。

1. アクション名を `sync_switchbot_scenes`、簡潔な説明を「SwitchBotシーンを同期」、タグを「システム」「メンテナンス」、AIからの直接呼び出しを不可にして、処理欄に [同期用JavaScript](examples/sync-switchbot-scenes.js) を貼り付ける。
2. 引数定義を `{"type":"object","properties":{"event":{"type":"object"}},"required":["event"],"additionalProperties":false}` にして保存する。
3. 毎日1回（例：03:00、Asia/Tokyo）のスケジュールを作り、保存した同期アクションを紐付ける。
4. スケジュールのテスト実行を1回行う。同期対象のシーンごとのアクションが「SwitchBotシーン」のタグに追加される（AIから直接呼び出し可能）。この操作はシーン自体を実行しない。

以降は同じスケジュールでシーンの追加・改名・削除が反映される。取得に失敗したときやシーン名が重複しているときは同期を失敗として扱い、削除しない。アクションの関数名はシーンIDから生成されるため、手作業で別のアクションに転用しない。同期前にシーンが改名・削除されていた場合は、そのシーンのアクションの実行を中止する。シーンが削除された場合に、そのアクションを呼ぶ別のスクリプトは自動更新されない。

画面・会話・自作アクションからのシーン操作は、受け付けた順に1件ずつ実行し、送信の間隔を最低5秒空けます。呼び出し元には実行結果を返します。待機中に呼び出しがキャンセルされたり期限を過ぎたりした操作は送信しません。

人感センサーの通知は、インターネットから届く Webhook で受けます。記録には SwitchBot アプリで付けたセンサーの名前が入るので、置いた場所が分かる名前を付けておきます（名前は起動時に取得します）。受けるには、受け口を公開して `plugins.switchbot.webhook_url` を書きます（[デプロイ](deploy.md#switchbot-の人感センサー)を参照）。

### 読み上げの声

読み上げは、音声合成ごとに別のコンテナで動くアダプタが行います。
サーバーは `config.yaml` の `tts.providers` に書いた URL へ読み上げを頼み、設定画面ではその中から選べます。
選んだものは保存して再起動後も引き継ぎ、まだ選んでいないときは先頭を使います。
`tts.providers` には既定値が無いので、必ず書きます（`config.sample.yaml` には VOICEVOX のずんだもんの1件を書いてあります）。

- VOICEVOX：[tts-voicevox](../services/tts-voicevox/README.md)。URL のクエリ `speaker` で声（スタイルID）を選びます
- ElevenLabs：[tts-elevenlabs](../services/tts-elevenlabs/README.md)。`.env` に `ELEVENLABS_API_KEY` を書き、URL のクエリ `voice_id` で声を選びます

ほかの音声合成を使うときは、次の約束を満たすアダプタを用意して、その URL を `tts.providers` に書きます。

```mermaid
sequenceDiagram
    participant S as smart-speaker
    participant A as アダプタ（tts.providers の url）
    S->>A: POST url（Content-Type: application/json）<br/>{"text": "こんにちは"}
    A-->>S: 200 audio/wav（リニアPCM・24000Hz・16bit・モノラル）
    Note over S,A: 失敗したら 2xx 以外を返す（本文はサーバーのログに出る）
```

- URL のパスとクエリは、サーバーが解釈せずにそのまま使います。声や話速などの指定は、アダプタがクエリから読みます
- サーバーは認証情報を送りません。外部サービスのキーはアダプタが持ち、アダプタは外に公開しない場所（同じ Docker のネットワークなど）に置きます

### Claude Code / Codex

Mac で [agent-bridge](../services/agent-bridge/README.md) を常駐させ、サーバーには環境変数 `AGENT_BRIDGE_TOKEN` と、`config.yaml` の `plugins.claudecode.url`（Claude Code）または `plugins.codex.url`（Codex）を設定します。
両方を使う場合は、同じブリッジのURLをそれぞれに設定します。URL に `/codex` を付ける必要はありません。
Codex は Mac に CLI をインストールしてログインしておきます。起動と承認の設定は agent-bridge の説明を参照してください。

### 外部イベント API

iPhone のショートカットなどから、任意のイベント名と JSON ペイロードを送れます。
アプリ独自の認証はないため、信頼できる自宅 LAN や Tailscale 経由で使用し、インターネットには公開しないでください。

```sh
curl -X POST http://<サーバー>:8081/api/events \
  -H 'Content-Type: application/json' \
  -d '{"name":"iphone_activity","payload":{"locked":false}}'
```

`name` は空でない文字列、`payload` は任意のJSON値（オブジェクト・配列・文字列・数値・真偽値・null）です。
受け付けると HTTP 202 を返し、会話に情報を追加します。受信だけでは頭脳AIに応答を依頼しません。
スケジュールは `trigger.source=external_event` を購読し、特定のイベント名だけで動かす場合は `trigger.title` にその名前を指定します。紐付けるアクションは `event` という object 型の唯一の必須引数を定義し、スクリプトで `args.event.metadata.name` と `args.event.metadata.payload` を参照できます。時刻で動くスケジュールも `args.event.created_at` に実行時刻が入ります。

頭脳 AI やアクションは汎用の会話履歴検索ツール `query_conversation_history` で最後に記録されたイベントを取得できます。

```json
{"where":{"source":"external_event","title":"iphone_activity"},"limit":1}
```

結果は `records` 配列で、未受信なら空配列です。イベントの発生時刻は `created_at`、ペイロードは `JSON.parse(record.text).payload` から取得できます。
独立した最新値の保管先はなく、退避済みの記録も含む会話履歴から取得します。
`where.created_at.lt` に RFC3339 の時刻を渡すと、その時刻より前の記録に絞り込めます。
同名・同じペイロードを繰り返し送っても、受信するたびにイベントとして記録します。

#### 旧位置情報APIからの切り替え

旧 `POST /api/location`、位置情報専用ツール `get_current_location`、位置情報専用の購読元 `user_location` は廃止しました。
利用者の居場所も新しい窓口で受信します。

```sh
curl -X POST http://<サーバー>:8081/api/events \
  -H 'Content-Type: application/json' \
  -d '{"name":"user_location","payload":{"place":"自宅"}}'
```

このAPIへ移行する際には、旧ツールと同じ名前・戻り値の自作アクション `get_current_location` を登録すると、それを呼ぶ既存の在宅判定アクションを変更せずに利用できます。
旧ツールが廃止された後、AI から呼べる引数なしのアクションとして次のスクリプトを登録してください。

```js
const result = query_conversation_history({
  where: {source:"external_event", title:"user_location"}, limit:1
});
if (result.error) return result;
const record = result.records[0];
const place = record ? JSON.parse(record.text).payload?.place : undefined;
return {
  location: typeof place === "string" && place
    ? {place: place, updated_at: record.created_at}
    : null
};
```

場所の変化で動かすスケジュールの購読条件は `source: external_event, title: user_location` とし、event引数を持つアクションを紐付けます。アクション内で現在のペイロードと同名の直前イベントを比較します。

```js
if (args.event.metadata.name === "user_location") {
  const previous = query_conversation_history({
    where: {source:"external_event", title:"user_location", created_at:{lt:args.event.created_at}}, limit:1
  });
  if (previous.error) throw new Error(previous.error);
  const place = args.event.metadata.payload?.place;
  const oldRecord = previous.records[0];
  const oldPlace = oldRecord ? JSON.parse(oldRecord.text).payload?.place : undefined;
  if (typeof place === "string" && typeof oldPlace === "string" && place && oldPlace && place !== oldPlace) {
    // 帰宅・外出の処理を実行する。
  }
}
return {};
```

旧APIの状態ファイルは新機能への自動移行を行いません。
新しいAPIから最初の位置情報を送るまでは、新しいツールでの現在地は未設定です。
既存の在宅関連スケジュールが動く前に、ショートカットから現在の場所を送信し、自作アクションの登録と購読条件の更新を行ってください。

#### iPhoneの利用状況を送る例

iPhoneのパーソナルオートメーションを15分間隔の時刻に設定し、共通のショートカットを実行します。
「デバイスの詳細を取得」でロック状態を調べ、ロックされていない場合だけ `POST /api/events` に次のJSONを送信します。

```json
{"name":"iphone_activity","payload":{"locked":false}}
```

ロック中は送信しません。後から `query_conversation_history({where:{source:"external_event",title:"iphone_activity"},limit:1})` で最後の受信時刻を取得できます。
ロック解除中であることは実際に操作していることを保証しないため、活動状況の判断材料の一つとして扱います。
