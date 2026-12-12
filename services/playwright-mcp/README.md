# Playwright MCP

ミニ PC のデスクトップで普段使っている Chrome を、smart-speaker の会話から操作します。
[公式 Playwright MCP](https://github.com/microsoft/playwright-mcp) を Chrome と同じユーザーの systemd サービスとして動かし、smart-speaker は既存の MCP 接続を使います。
Chrome は起動しておき、ログインはブラウザで済ませます。

```mermaid
flowchart LR
  speaker[smart-speaker コンテナ] -->|HTTP / MCP| mcp[ホスト上の Playwright MCP]
  mcp --> extension[Chrome 拡張機能]
  extension --> chrome[普段使っている Chrome]
  chrome --> output[画面・音声出力]
```

## 導入・更新

ミニ PC に Docker、Node.js 22 以降と npm、Chrome、systemd のユーザーサービスが必要です。
Node は SSH の `PATH`、または mise の shim から使えるようにします。
デスクトップへログインし、Chrome に [Playwright 拡張機能](https://github.com/microsoft/playwright/tree/main/packages/extension#readme)を入れてください。

1. 拡張機能の画面から `PLAYWRIGHT_MCP_EXTENSION_TOKEN` をコピーし、Mac のリポジトリ直下の `.env` に書きます。
   この値は Chrome の接続承認を省くためのもので、MCP の HTTP 認証用ではありません。
2. Mac で実行します。接続先は既存の Docker context `production` です。

   ```sh
   ./services/playwright-mcp/deploy.sh
   # worktree から、メインの .env を使う場合
   ./services/playwright-mcp/deploy.sh /path/to/smart-speaker/.env
   ```

   起動ファイルと固定バージョンの依存を `~/.local/share/smart-speaker/playwright-mcp/` に導入します。
   `.env` からは拡張機能トークンだけを SSH の標準入力で送り、`~/.config/smart-speaker/playwright-mcp.env` に所有者だけが読める権限で保存します。
   デスクトップの環境変数は systemd のユーザーマネージャーから引き継ぎ、ログイン時に起動、ログアウト時に停止します。
3. `config.yaml` の `plugins.mcp.servers` に [設定例](../../config.sample.yaml)の `playwright` を追加し、[通常のデプロイ](../../docs/deploy.md#デプロイ)を行います。

`--extension --no-tab-group` で既存の Chrome につなぎ、操作するタブを自動でグループ化しません。
トークンを更新した場合も、手順 1 と 2 を実行します。

## 接続できる範囲

MCP は `docker0` の IPv4 アドレスのポート `8931` だけで待ち受けます。
Compose の `host.docker.internal:host-gateway` で、コンテナから `http://host.docker.internal:8931/mcp` に接続します。
LAN・Tailscale のアドレスでは待ち受けず、ポート転送も追加しません。
ホストとほかの Docker コンテナも接続できるため、このホスト上のプロセス・コンテナを信頼する構成です。HTTP の認証は追加しません。
`--allowed-hosts` は Host ヘッダーの検査であり、クライアントの認証ではありません。
`allowed_tools` は会話に出す操作を絞る設定であり、MCP 自体へのアクセス制御ではありません。

## 状態確認・停止

以下はミニ PC に SSH して実行します。

```sh
systemctl --user status smart-speaker-playwright-mcp
journalctl --user -u smart-speaker-playwright-mcp -n 50 --no-pager
systemctl --user restart smart-speaker-playwright-mcp
systemctl --user disable --now smart-speaker-playwright-mcp
```

音声は Chrome が選んでいるミニ PC の出力先から出ます。
モニターから出したい場合は、デスクトップのサウンド設定で出力先を選んでください。
