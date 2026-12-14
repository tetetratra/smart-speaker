# Playwright MCP

[公式 Playwright MCP](https://github.com/microsoft/playwright-mcp) を、既存の Chrome に拡張機能経由で接続するための起動設定です。
操作するタブを自動でグループ化しない設定にしています。
MCP が Chrome を起動するときは、`chrome-kiosk.sh` を通してキオスクモードにします。

```mermaid
flowchart LR
  client[MCP クライアント] -->|HTTP / MCP| mcp[Playwright MCP]
  mcp --> extension[Chrome 拡張機能]
  extension --> chrome[Chrome]
  chrome --> output[画面・音声出力]
```

## 実行環境と接続準備

Node.js 22 以降と npm、Chrome、ログイン済みのデスクトップセッションが必要です。
Chrome に [Playwright 拡張機能](https://github.com/microsoft/playwright/tree/main/packages/extension#readme)を入れ、Web サイトへのログインは Chrome で済ませます。

接続のたびに出る承認画面を省くには、拡張機能の画面からトークンをコピーし、起動するプロセスの環境変数 `PLAYWRIGHT_MCP_EXTENSION_TOKEN` に設定します。
この値は Chrome への接続に使うもので、MCP の HTTP 認証用ではありません。

## 直接起動する

Chrome と同じユーザーのデスクトップセッションで、リポジトリ直下から実行します。

```sh
cd services/playwright-mcp
npm install
node node_modules/@playwright/mcp/cli.js \
  --extension --no-tab-group --executable-path "$PWD/chrome-kiosk.sh" \
  --host 127.0.0.1 --port 8931
```

MCP クライアントの接続先は `http://127.0.0.1:8931/mcp` です。同じホストから接続できます。
停止するには、このコマンドを実行した端末で `Ctrl+C` を押します。
常駐させる場合は、利用する環境のプロセス管理方法に合わせて起動してください。

キオスク指定は Chrome の起動時に適用されます。通常表示の Chrome が動いている場合は、一度終了してから MCP で操作してください。
タブ自体は残りますが、タブバーやアドレスバーは表示されません。タブの追加・切り替え・終了は MCP から行えます。
キオスク表示のウィンドウを閉じるには `Alt+F4` を押します。

音声は Chrome が選んでいる出力先から出ます。
出力先を変える場合は、デスクトップのサウンド設定で選んでください。

## 付属スクリプトで常駐させる

`deploy.sh` は、Linux 上の systemd ユーザーサービスとして導入・更新するためのスクリプトです。
この方法では、接続先に Docker と `ip` コマンド、systemd のユーザーサービスが必要です。
Node と npm は SSH の `PATH` から使えるようにします。
導入元には、このリポジトリ、Node.js 22 以降、Docker CLI、SSH と、接続先を指す Docker context `production` を用意します。

1. 導入元のリポジトリ直下の `.env` に `PLAYWRIGHT_MCP_EXTENSION_TOKEN` を書きます。
2. リポジトリ直下で実行します。

   ```sh
   ./services/playwright-mcp/deploy.sh
   # 別の .env を指定する場合
   ./services/playwright-mcp/deploy.sh /path/to/.env
   ```

   起動ファイルと固定バージョンの依存を、接続先の `~/.local/share/smart-speaker/playwright-mcp/` に導入します。
   `.env` からはトークンだけを SSH の標準入力で送り、`~/.config/smart-speaker/playwright-mcp.env` に所有者だけが読める権限で保存します。
   デスクトップの環境変数は systemd のユーザーマネージャーから引き継ぎ、ログイン時に起動、ログアウト時に停止します。

トークンを更新した場合も、この導入手順を実行します。

### 接続できる範囲

付属の `start.sh` は `docker0` の IPv4 アドレスのポート `8931` だけで待ち受け、Host ヘッダー `host.docker.internal:8931` を受け付けます。
コンテナから接続する場合は、`host.docker.internal:host-gateway` をホスト名の設定に追加し、`http://host.docker.internal:8931/mcp` に接続します。
LAN・Tailscale のアドレスでは待ち受けず、ポート転送も追加しません。
ホストとほかの Docker コンテナも接続できるため、このホスト上のプロセス・コンテナを信頼する構成です。HTTP の認証は追加しません。
`--allowed-hosts` は Host ヘッダーの検査であり、クライアントの認証ではありません。

### 状態確認・停止

以下は導入先に SSH して実行します。

```sh
systemctl --user status smart-speaker-playwright-mcp
journalctl --user -u smart-speaker-playwright-mcp -n 50 --no-pager
systemctl --user restart smart-speaker-playwright-mcp
systemctl --user disable --now smart-speaker-playwright-mcp
```
