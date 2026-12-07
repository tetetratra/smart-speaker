# agent-bridge

手元のMacで常駐し、smart-speakerからの依頼でClaude CodeやCodexに作業させるブリッジです。
サーバー側の設定は [セットアップ](../../docs/setup.md#claude-code) を参照してください。

Claude Code は `auto` モードで動くため、頼んだ操作は承認なしで実行されることがあります。
危険な操作を必ず承認に回したい場合は、Mac 側の `~/.claude/settings.json` の `permissions.ask` に `Bash(git push:*)` などのルールを足してください。`ask` ルールに当たった操作は、`auto` モードでも承認依頼になります。

- Node.js 22.18以降が必要です。TypeScriptのファイルを、Nodeの型除去でそのまま実行します。ビルドは不要です。
- 依存は `@anthropic-ai/claude-agent-sdk` だけです。HTTPサーバーとCodexとの通信はNode標準機能で実装しています。
- Claude Codeを使う場合は、CLIでサブスクリプションにログインします（`claude` を一度起動します）。
- Codexを使う場合は、MacにCodex CLIをインストールして `codex login` でログインします。検証済みのCLIは `0.166.0` です。LaunchAgentの `PATH` に `codex` の場所を含めるか、`AGENT_BRIDGE_CODEX_PATH` に実行ファイルの絶対パスを設定します。

## Codexの動かし方

サーバーの `config.yaml` に `plugins.codex.url` を設定すると、`ask_codex`・`answer_codex_permission`・`cancel_codex`・`list_codex_sessions`・`read_codex_session` を使えます。
URLはClaude Codeと同じブリッジのアドレスです。片方だけ有効にすることもできます。共有トークン、作業ディレクトリの候補、通知先、LaunchAgentは共通です。

Codexは[公式app-server API](https://developers.openai.com/codex/app-server/)を標準入出力で起動します。
作業ごとにプロセスを起動し、終了・取り消し時に閉じます。モデルと推論量はMacのCodex設定を引き継ぎます。
新規依頼、続き、作業中の追加依頼、承認、取り消し、既存セッションの一覧・内容読み出しを公式APIで扱い、記録ファイルを直接読み取ることや、bridge独自の状態ファイルの保存はしません。
一覧・再開・読み出しは `AGENT_BRIDGE_WORKDIRS` の場所で始めたセッションだけが対象です。bridgeの再起動後も履歴から再開できますが、別のアプリで実行中の作業の取り消しは扱いません。

実行は `workspace-write` と `on-request`、承認先は `auto_review` を新規依頼・再開・各ターンの開始時に明示します。
通常の編集は作業場所と一時ディレクトリで行い、シェルのネットワークアクセスは既定で無効にします。必要な権限をCodexが要求した場合は、[Codexの自動審査](https://github.com/openai/codex/blob/main/codex-rs/app-server-protocol/schema/typescript/v2/ApprovalsReviewer.ts)が依頼内容と操作のリスクを確認し、許可・拒否を判断します。自動審査で拒否される操作は残ります。Web検索などはMacのCodex設定に従います。
連携サービスまで承認依頼が届いた場合は、音声で許可・拒否を答えられます。その場合の承認はその操作だけ、追加権限はそのターンだけに限定し、恒久的な許可ルールは作りません。
承認対象が大きすぎて表示できない場合や、選択式の質問・MCPの対話など未対応の確認が必要な場合は失敗を通知します。その場合はPCで該当セッションを開いて続けてください。
履歴は1ターンずつ読みますが、1ターンの応答だけで8MiBを超える場合は読み出しを止めます。その場合もPCで内容を確認してください。

## 設定（環境変数）
設定は環境変数で渡します。常駐させるときは、リポジトリ直下の `.envrc`（direnvで読む、Git管理外のファイル）に書きます。
共有トークン `AGENT_BRIDGE_TOKEN` は、サーバーのシークレットと一緒に `.env` に書き、`.envrc` の `dotenv` で読み込みます。サーバーのデプロイも同じ `.env` を読むため、1か所に書くだけで済みます。

| 変数 | 必須 | 説明 |
| --- | --- | --- |
| `AGENT_BRIDGE_LISTEN` | ○ | 待ち受けるアドレス。例: `100.x.y.z:8787`（MacのTailscale IP） |
| `AGENT_BRIDGE_TOKEN` または `AGENT_BRIDGE_TOKEN_FILE` | ○ | smart-speakerと共有するトークン（16文字以上）。ファイルから読む場合は後者 |
| `AGENT_BRIDGE_WORKDIRS` | ○ | 両エージェントの作業ディレクトリの候補。`名前=絶対パス` をカンマ区切りで並べ、先頭を既定にする。例: `work=$HOME/p/work,speaker=$HOME/p/smart-speaker`。音声エージェントは名前で場所を選ぶ。一覧に出すのも、これらのディレクトリのセッションだけ |
| `AGENT_BRIDGE_EVENTS_URL` | ○ | 通知先。例: `http://<サーバーのTailscale IP>:8081/api/agent-events` |
| `AGENT_BRIDGE_CLAUDE_PATH` | | 使う `claude` の場所。未設定ならSDK同梱のClaude Code |
| `AGENT_BRIDGE_CODEX_PATH` | | 使う `codex` の実行ファイル。未設定なら `PATH` から検索 |
| `AGENT_BRIDGE_PERMISSION_TIMEOUT_SECONDS` | | 承認の返事を待つ秒数。既定300 |
| `AGENT_BRIDGE_TASK_TIMEOUT_SECONDS` | | 1つの作業の上限秒数。既定3600 |
| `AGENT_BRIDGE_MAX_TASKS` | | 両エージェントで同時に動かす作業の合計。既定1 |

次の環境変数は、両エージェントへ引き継ぎません。

- `ANTHROPIC_` と `CLAUDE` で始まるもの。Claude Codeのデスクトップアプリから起動すると、これらの変数のせいでログインが使えなくなるためです。
- `AGENT_BRIDGE_` で始まるもの。共有トークンがあると、Claude Codeが自分の承認依頼を自分で許可できてしまうためです。
- 名前が `_TOKEN`、`_KEY`、`_SECRET`、`_PASSWORD` で終わるもの。`.env` から読み込んだサーバー用のシークレット（`OPENAI_API_KEY` など）を渡さないためです。

## 起動
```sh
cd services/agent-bridge
npm install
AGENT_BRIDGE_LISTEN=127.0.0.1:8787 AGENT_BRIDGE_TOKEN=... AGENT_BRIDGE_WORKDIRS=work=$HOME/work \
  AGENT_BRIDGE_EVENTS_URL=http://127.0.0.1:8081/api/agent-events npm start
```

テストと型チェック:
```sh
npm test
npm run typecheck
```

## LaunchAgentで常駐させる
worktreeは消えることがあるので、以下はリポジトリの本来の場所（メインのチェックアウト）で行います。

1. リポジトリ直下の `.env` に `AGENT_BRIDGE_TOKEN` を書きます（`openssl rand -hex 32` などで作った値）。
   `.envrc` に、`.env` を読み込む `dotenv` と、残りの必須の変数を書き、`direnv allow` で許可します。
   ```sh
   dotenv
   export AGENT_BRIDGE_LISTEN=<MacのTailscale IP>:8787
   export AGENT_BRIDGE_WORKDIRS="work=$HOME/work,speaker=$HOME/p/smart-speaker"
   export AGENT_BRIDGE_EVENTS_URL=http://<サーバーのTailscale IP>:8081/api/agent-events
   ```
2. 依存を入れます。
   ```sh
   (cd services/agent-bridge && npm install)
   ```
3. LaunchAgentの設定ファイル（plist）を書き出します。リポジトリ直下で実行すると、`node` と `direnv` の場所、リポジトリの場所が埋まります。
   起動するのは `bin/smart-speaker-agent-bridge` です。このスクリプトが `direnv exec` で `.envrc` を読み込んでから、ブリッジを起動します。macOSの「バックグラウンドでのアクティビティ」の通知や一覧には、このスクリプトの名前が出ます。
   `PATH` には、`node` と `direnv` の場所に加えて、次のものを含めます。
   - `git`（`/usr/bin`）。セッションの一覧でworktreeを判定するためにSDKが使います。
   - `/usr/sbin`。`.envrc` の中で `ipconfig` などを使っている場合に必要です。
   ```sh
   NODE="$(node -p process.execPath)"
   DIRENV="$(command -v direnv)"
   cat > ~/Library/LaunchAgents/com.tetetratra.smart-speaker.agent-bridge.plist <<EOF
   <?xml version="1.0" encoding="UTF-8"?>
   <!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
   <plist version="1.0">
   <dict>
     <key>Label</key>
     <string>com.tetetratra.smart-speaker.agent-bridge</string>
     <key>ProgramArguments</key>
     <array>
       <string>$PWD/services/agent-bridge/bin/smart-speaker-agent-bridge</string>
     </array>
     <key>WorkingDirectory</key>
     <string>$PWD/services/agent-bridge</string>
     <key>EnvironmentVariables</key>
     <dict>
       <key>PATH</key>
       <string>$(dirname "$NODE"):$(dirname "$DIRENV"):/usr/bin:/bin:/usr/sbin:/sbin</string>
       <key>LANG</key>
       <string>ja_JP.UTF-8</string>
     </dict>
     <key>RunAtLoad</key>
     <true/>
     <key>KeepAlive</key>
     <true/>
     <key>ThrottleInterval</key>
     <integer>10</integer>
     <key>StandardOutPath</key>
     <string>$HOME/Library/Logs/smart-speaker-agent-bridge.log</string>
     <key>StandardErrorPath</key>
     <string>$HOME/Library/Logs/smart-speaker-agent-bridge.log</string>
   </dict>
   </plist>
   EOF
   plutil -lint ~/Library/LaunchAgents/com.tetetratra.smart-speaker.agent-bridge.plist
   ```
4. 読み込みます。
   ```sh
   launchctl bootstrap gui/$(id -u) ~/Library/LaunchAgents/com.tetetratra.smart-speaker.agent-bridge.plist
   ```

`.envrc` や `.env` を変えたときは、再起動して読み直させます。
```sh
launchctl kickstart -k gui/$(id -u)/com.tetetratra.smart-speaker.agent-bridge
```

plistを変えたときや、`node` を別のバージョンに上げたとき（plistには手順3の時点の `node` の場所が入ります）は、`launchctl bootout gui/$(id -u)/com.tetetratra.smart-speaker.agent-bridge` で外してから、手順3と4をやり直します。

Tailscaleより先に起動するとアドレスを確保できずに終了しますが、`KeepAlive` で再起動します。
Tailscaleのアクセス制御で、サーバーからMacの待ち受けポートへの通信だけを許可しておくと安全です。

## API

以下はClaude Codeの経路です。Codexは各パスの先頭に `/codex` を付けます（例: `/codex/tasks`）。
返却する `session_id` はCodexのスレッドIDです。Codexの追加依頼は `turn/steer` の成功後に `appended` を返し、終わり際など受け付けられない場合は409にします。
承認・完了・失敗の通知には、両エージェントとも `agent: "claude" | "codex"` を必ず付け、`/api/agent-events` へ送ります。省略・空文字・未知の値は400で拒否します。
すべて `Authorization: Bearer <トークン>` が必要です（`/healthz` を除く）。

| メソッドとパス | 用途 |
| --- | --- |
| `POST /tasks {input, session_id, workdir}` | 作業を始める。`workdir` は作業ディレクトリの候補の名前で、空なら先頭の候補。続き（`session_id` あり）はセッションを始めた場所で再開する。`202 {status: "started", task_id, session_id, workdir}`。同じセッションが作業中なら、その作業への追加の依頼として流し込み（`priority: "next"`）、`202 {status: "appended", ...}` を返す。`task_id` は実行中の作業のもので、完了通知は作業全体で1回だけ届く。400はない名前（候補の一覧つき）、409は作業が最初の結果を返した後で追加の依頼を受け付けられない、429は同時実行数の上限、404はセッションがない |
| `POST /permissions/{request_id} {allow, message}` | 承認依頼に答える。`204`。404は保留中の依頼がない |
| `POST /tasks/{task_id}/cancel` | 作業を止める。`204` |
| `POST /sessions/{session_id}/cancel` | セッションで実行中の作業を止める。`204`。404は実行中の作業がない |
| `GET /tasks/{task_id}` | 作業の状態（動作確認用） |
| `GET /sessions?limit=20` | すべての候補のセッション一覧（新しい順）。`{workdirs, sessions}` を返し、各セッションに `workdir` が入る。実行中なら `task_id` も入る |
| `GET /sessions/{session_id}/messages?limit=10&offset=0` | 会話の内容。`offset` は新しい側から数える |
| `GET /healthz` | 死活確認 |
