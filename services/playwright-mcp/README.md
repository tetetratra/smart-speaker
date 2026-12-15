# Playwright MCP

[公式 Playwright MCP](https://github.com/microsoft/playwright-mcp) を、ミニPCで動いている Chrome に CDP 経由で接続します。スピーカー本体の MCP 接続先やツールは変わりません。既存の Chrome プロファイルを使うので、サイトのログインを維持したまま、手で開いたタブも操作対象になります。Playwright 用のタブグループは作りません。

## Chrome の準備

Chrome 144 以降が必要です。ミニPCの普段の Chrome で `chrome://inspect/#remote-debugging` を開き、このブラウザのリモートデバッグを許可してください。Chrome に接続ダイアログが出たらミニPCで承認します。Chrome は自動起動しません。接続中は Chrome が自動操作の通知バーを表示します。

常駐する Playwright MCP は `--shared-browser-context` を使い、接続保持サービスが同じブラウザへの接続を1本残します。スピーカー本体だけを再起動する場合は、同じタブを引き継げます。Chrome や Playwright MCP 自体を再起動した場合は、Chrome で新しい接続の許可が必要です。許可を拒否した場合は、設定を確認してから接続保持サービスだけを再起動してください。

## 導入・更新

導入先に Node.js 22 以降・npm、Python 3、Docker、`ip`、systemd のユーザーサービスが必要です。導入元の Docker context `production` は導入先の SSH 接続を指すようにしてください。拡張機能やそのトークンは不要です。

```sh
./services/playwright-mcp/deploy.sh
```

このスクリプトは Playwright MCP 自体も再起動します。スピーカー本体だけのデプロイでは実行しないでください。

### 接続できる範囲

Playwright MCP は `docker0` のホストゲートウェイのポート `8931` で待ち受けます。スピーカーからは従来と同じ `http://host.docker.internal:8931/mcp` に接続します。LAN・Tailscale には公開せず、Chrome の CDP 接続もミニPC内に閉じます。MCP に接続できるクライアントは同じログイン状態とタブにアクセスできるので、このホストの信頼できるプロセス・コンテナだけに接続させてください。

### 状態確認・再許可

導入先で実行します。

```sh
systemctl --user status smart-speaker-playwright-mcp smart-speaker-playwright-mcp-keeper
journalctl --user -u smart-speaker-playwright-mcp-keeper -n 30 --no-pager
systemctl --user restart smart-speaker-playwright-mcp-keeper
```
