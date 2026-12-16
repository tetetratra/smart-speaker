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

シークレットは、リポジトリ直下の `.env`（Git 管理外のファイル）に `名前=値` の形で書きます。項目は [.env.sample](../.env.sample) を参照してください。
必須は `OPENAI_API_KEY` だけで、ほかは使う機能に応じて設定します。

- `docker compose` が `.env` を読み、書いた変数をすべてサーバーのコンテナに渡します。
- 新しい変数（`config.yaml` の `${...}` で参照する MCP サーバーのシークレットなど）を足すときも、`.env` に書くだけで済みます。
- Docker を使わずに `go run` で動かす場合や、Mac で agent-bridge を動かす場合は、シェルの環境変数として値が要ります。リポジトリ直下の `.envrc`（direnv で読む、Git 管理外のファイル）に `dotenv` と書くと、`.env` を読み込めます。

## 起動

```sh
docker compose up --build
```

`http://localhost:5173` を開きます（マイクの許可が必要です）。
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

`http://127.0.0.1:18081` を開いて接続します。
別のターミナルから発話を送れます。音が鳴っている間に 2 つ目を送ると、割り込みを再現できます。

```sh
curl -X POST http://127.0.0.1:18082/debug/utterance -d '{"text":"最初の会話"}'
curl -X POST http://127.0.0.1:18082/debug/utterance -d '{"text":"割り込み後の会話"}'
```

「ホワイトボード:」で始まる発話を送ると、振り分けで頭脳AIに任され、頭脳AIがツール（`set_whiteboard`）を呼んでから答えを返します。頭脳AIとツールの経路を確かめるときに使います。

```sh
curl -X POST http://127.0.0.1:18082/debug/utterance -d '{"text":"ホワイトボード:今日の予定"}'
```

偽APIのエラーは、次の操作で切り替えられます。メッセージを設定して画面から文章を送ると、ホワイトボードと会話履歴でAPIのエラーメッセージを確認できます。空文字に戻すと通常の応答へ戻ります。

```sh
curl -X POST http://127.0.0.1:18082/debug/api-error -d '{"message":"API verification error"}'
curl -X POST http://127.0.0.1:18082/debug/api-error -d '{"message":""}'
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

シーンは起動時に SwitchBot から取得します。シーンを足したら、サーバーを再起動します。

画面・会話・自作アクションからのシーン操作は、受け付けた順に1件ずつ実行し、送信の間隔を最低1秒空けます。呼び出し元には実行結果を返します。待機中に呼び出しがキャンセルされたり期限を過ぎたりした操作は送信しません。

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

### 現在地 API

iPhone のショートカットなどから、今いる場所を文字列で送れます。
アプリ独自の認証はないため、自宅 LAN か Tailscale 経由で使います。

```sh
curl -X POST http://<サーバー>:8081/api/location \
  -H 'Content-Type: application/json' \
  -d '{"place":"home"}'
```

ショートカットでは「URL の内容を取得」で、方法を POST、要求本文を JSON にし、`place` に場所の名前を入れます。
