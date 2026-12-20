# 本番環境へのデプロイ

> [!NOTE]
> このファイルは、本番サーバーへデプロイして動かし続けるための手順（初回の準備・デプロイ・本番だけで要る外部サービスの認可や準備）だけを書きます。
> 手元で動かす手順は [setup.md](setup.md)、設定項目の説明や既定値は [config.sample.yaml](../config.sample.yaml) に書き、アプリの動きの説明はここに書きません。

本番サーバーへは、手元の PC から Docker の SSH 接続でイメージをビルド・起動します。

## 準備（初回だけ）

1. 本番サーバーを指す `production` という Docker context を作ります。

   ```sh
   docker context create production --docker "host=ssh://<user>@<本番サーバーのIP>"
   ```

2. リポジトリ直下に `config.yaml` を用意します。イメージに含めて本番へ送られます。無いとデプロイスクリプトは止まります。
3. リポジトリ直下に、シークレットを書いた `.env` を用意します（[.env.sample](../.env.sample) をコピーして値を書く。[セットアップ](setup.md#設定)も参照）。無いとデプロイスクリプトは止まります。
4. 本番サーバーで `ip` コマンドと `tailscale ip -4` を使えるようにし、LAN IP はルーターの DHCP 予約などで固定します。

デプロイスクリプトは、本番サーバーの LAN IP と Tailscale IP を取得して `RTC_ICE_ADVERTISE_IPS` に渡します。本番用の IP を `config.yaml` に書く必要はありません。

メモリ・スケジュール・Google のトークン・まどろみモードの設定は、本番サーバーの `/var/lib/smart-speaker/data` に保存されます。バックアップやトークンの置き直しは、このディレクトリに対して行います。

会話と添付画像は長期メモリ化後も残るため、空き容量に注意してください。初回のアーカイブ後は旧版で履歴を読み込めないため、更新前に `conversation-history.json` と `conversation-images/` を一緒にバックアップしてください。

WebRTC 用の UDP ポート `50000-50100` はホストへ公開しますが、ルーターでインターネット向けのポート転送はしないでください。
外出先からは、tailnet に参加した端末で本番サーバーの Tailscale アドレスへ接続します。

## デプロイ

リポジトリの本来の場所（git worktree ではなく、メインのチェックアウト）で、main を最新にしてから実行します。

```sh
./scripts/deploy.sh
```

- `docker compose` が `.env` を読んでシークレットをコンテナへ渡すので、direnv を通す必要はありません。
- worktree から実行すると、Compose のプロジェクト名が変わり、本番でコンテナが二重に起動します。
- worktree には Git 管理外の `config.yaml` や `.env` が無いため、そもそも失敗します。
- スクリプトは最後に、起動直後のサーバーのログを30行だけ出して終わります。続けてログを見るときは、最後に表示されるコマンドで追います。

本番のコンテナを止めるときは `./scripts/stop.sh` を使います。

### Realtime 接続の復旧

サーバーから Realtime API への接続が失敗すると、最初の失敗のあと1、2、4、8、16、32、64、128秒待って再試行します。8回目も失敗したら、それ以降は自動で接続しません。音声や画面の再接続では解除されないので、サーバーログで失敗の原因を確認・解消したあとにサーバー本体を再起動してください。


## 外部サービスの認可と準備

- stdio の MCP サーバー（`command`）は、本番では Docker コンテナの中で動きます。使うコマンドをイメージに入れておく必要があります。

### SwitchBot の人感センサー

SwitchBot は人感センサーの通知をインターネットから Webhook で送ってくるので、受け口だけを Tailscale Funnel で公開します。
Funnel はポート単位で公開します（使えるのは 443・8443・10000）。tailnet の中だけに出しているほかのサービスと同じポートを使うと、そのサービスまで公開されるため、空いている 10000 を使い、Webhook のパスだけを転送します。

1. 推測されにくい文字列を作ります（例: `openssl rand -hex 16`）。以下の `<ランダムな文字列>` に使います。
2. 本番サーバーで、Webhook のパスだけを公開します。初めて Funnel を使うときは、tailnet での許可を求められます。

   ```sh
   sudo tailscale funnel --bg --https=10000 --set-path=/switchbot/webhook/<ランダムな文字列> http://127.0.0.1:8081/switchbot/webhook/<ランダムな文字列>
   ```

3. `config.yaml` の `plugins.switchbot.webhook_url` に `https://<マシン名>.<tailnet名>.ts.net:10000/switchbot/webhook/<ランダムな文字列>` を書き、デプロイします。
   起動時に、アカウントに人感センサーがあれば、この URL を SwitchBot に登録します。
   別の URL がすでに登録されていて登録できなかったときは、サーバーのログに残ります。
