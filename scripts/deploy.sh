#!/usr/bin/env bash
set -euo pipefail

# 以下のコマンドでContextの作成は完了している前提
# docker context create production --docker "host=ssh://<user>@<ip>"

CONTEXT_NAME="production"
COMPOSE_ARGS=(-f docker-compose.yml -f docker-compose.shell.yml)

# config.yaml はイメージに含めて本番へ送る。無くてもビルドは通り、本番が既定値で動いてしまうため、ここで止める。
if [[ ! -f config.yaml ]]; then
  echo "config.yaml がありません。config.sample.yaml をもとに作成してから、リポジトリ直下で実行してください。" >&2
  exit 1
fi

# シークレットは .env からコンテナへ渡す。無いと本番のサーバーが OPENAI_API_KEY 無しで起動に失敗し続けるため、ここで止める。
if [[ ! -f .env ]]; then
  echo ".env がありません。.env.sample をもとに作成してから、リポジトリ直下で実行してください。" >&2
  exit 1
fi

production_docker_host="$(
  docker context inspect "$CONTEXT_NAME" --format '{{ (index .Endpoints "docker").Host }}'
)"
if [[ "$production_docker_host" != ssh://* ]]; then
  echo "Docker context '$CONTEXT_NAME' の接続先はSSH形式である必要があります。" >&2
  exit 1
fi

# デプロイ元PCではなく、本番サーバー自身のLAN IPとTailscale IPを取得する。
RTC_ICE_ADVERTISE_IPS="$(
  ssh "$production_docker_host" '
    set -eu

    default_interface="$(ip -4 route show default | sed -n "1s/.* dev \([^ ]*\).*/\1/p")"
    if [ -z "$default_interface" ]; then
      echo "本番サーバーのデフォルトネットワークインターフェースを取得できません。" >&2
      exit 1
    fi

    lan_ip="$(ip -4 -o address show dev "$default_interface" scope global | sed -n "1s/.* inet \([^/]*\)\/.*/\1/p")"
    if [ -z "$lan_ip" ]; then
      echo "本番サーバーのLAN IPを取得できません。" >&2
      exit 1
    fi

    tailscale_ip="$(tailscale ip -4)"
    if [ -z "$tailscale_ip" ]; then
      echo "本番サーバーのTailscale IPを取得できません。" >&2
      exit 1
    fi

    printf "%s,%s\n" "$lan_ip" "$tailscale_ip"
  '
)"
export RTC_ICE_ADVERTISE_IPS

# .env とシェルの環境変数の優先順位はComposeと揃える。秘密の値は出力せず、登録先だけ取得する。
chrome_extension_dir="$(
  docker compose "${COMPOSE_ARGS[@]}" config --environment | sed -n 's/^SMART_SPEAKER_CHROME_EXTENSION_DIR=//p'
)"

current_context="$(docker context show)"
restore_context() {
  docker context use "$current_context"
}
# restore_context が必ず実行されるように、EXITトラップを設定
trap restore_context EXIT

docker context use "$CONTEXT_NAME"
docker compose "${COMPOSE_ARGS[@]}" up -d --build --remove-orphans

# デプロイのたびに増える、使われなくなったイメージと古いビルドキャッシュを消す。
# 本番の Docker はビルドキャッシュを自動では消さないため、放っておくとディスクを使い切る（#341）。
# キャッシュは量ではなく期限で消し、apt や go mod download などの層は残して次のビルドを遅くしない。
# 名前付きのイメージ（退避用のタグなど）は消さない。消せなくてもデプロイは済んでいるので、警告だけにする。
docker image prune -f || echo "使われなくなったイメージを消せませんでした。" >&2
docker builder prune -f --filter until=168h || echo "古いビルドキャッシュを消せませんでした。" >&2

# 起動直後のログを少しだけ見せて終える。ログを流し続けると、スクリプトが終わらず、終わったことを機械的に判断できない。
# 起動を待つため、数秒おいてから出す。続けて見たいときは、表示する案内のコマンドで追う。
sleep 5
docker compose "${COMPOSE_ARGS[@]}" logs --tail=30 server
echo "ログを追うには: docker --context $CONTEXT_NAME compose ${COMPOSE_ARGS[*]} logs -f server"

# Chrome拡張も同じLinux端末に読み込み済みの場合だけ、登録済みのディレクトリを更新する。
if [[ -n "$chrome_extension_dir" ]]; then
  ./scripts/deploy-extension.sh "$production_docker_host" "$chrome_extension_dir"
fi
