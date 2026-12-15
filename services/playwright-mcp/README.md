# Playwright MCP

[公式 Playwright MCP](https://github.com/microsoft/playwright-mcp) を、同じホスト上で起動している Chrome に CDP 経由で接続するための起動設定です。既存の Chrome プロファイルを使うため、ログイン状態を引き継ぎ、既に開いているタブを操作できます。

## 実行環境と接続準備

Node.js 22 以降と npm、Chrome 144 以降、ログイン済みのデスクトップセッションが必要です。操作対象の Chrome で `chrome://inspect/#remote-debugging` を開き、リモートデバッグを有効にします。接続を求めるダイアログが出たら、Chrome 上で許可します。Chrome は自動起動しません。接続中は Chrome に自動操作の通知バーが表示されます。

常駐する Playwright MCP は `--shared-browser-context` を使い、接続保持サービスが同じブラウザへの接続を1本残します。MCP クライアントだけを再起動した場合は、同じタブを引き継げます。Chrome や Playwright MCP 自体を再起動した場合は、Chrome で新しい接続の許可が必要です。許可を拒否した場合は、設定を確認してから接続保持サービスだけを再起動してください。

## 付属スクリプトで常駐させる

`deploy.sh` は Linux 上の systemd ユーザーサービスとして導入・更新するためのスクリプトです。導入先には前述の要件に加えて Python 3、Docker、`ip` コマンドが必要です。導入元では、Docker context `production` が導入先の SSH 接続を指すように設定します。拡張機能や拡張機能のトークンは不要です。

```sh
./services/playwright-mcp/deploy.sh
```

このスクリプトは Playwright MCP 自体も再起動します。MCP クライアントだけを更新する場合は、実行する必要はありません。

### 接続できる範囲

Playwright MCP は `docker0` のホストゲートウェイのポート `8931` で待ち受けます。コンテナからは `host.docker.internal:host-gateway` をホスト名の設定に追加し、`http://host.docker.internal:8931/mcp` に接続します。LAN や VPN のアドレスでは待ち受けず、Chrome の CDP 接続も同じホスト内に限ります。MCP に接続できるクライアントは同じログイン状態とタブにアクセスできるので、このホストの信頼できるプロセス・コンテナだけに接続させてください。

### 状態確認・再許可

導入先で実行します。

```sh
systemctl --user status smart-speaker-playwright-mcp smart-speaker-playwright-mcp-keeper
journalctl --user -u smart-speaker-playwright-mcp-keeper -n 30 --no-pager
systemctl --user restart smart-speaker-playwright-mcp-keeper
```
