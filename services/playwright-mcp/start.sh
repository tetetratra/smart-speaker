#!/usr/bin/env bash
set -euo pipefail

: "${PLAYWRIGHT_MCP_EXTENSION_TOKEN:?Chrome 拡張機能のトークンが必要です}"

# LAN や Tailscale のアドレスには公開せず、Docker のホストゲートウェイだけで受ける。
host_ip="$(ip -4 -o addr show docker0 | awk '{split($4, address, "/"); print address[1]}')"
if [[ -z "$host_ip" ]]; then
  echo "Docker のホストゲートウェイを取得できません。Docker を起動してください。" >&2
  exit 1
fi

cd "$(dirname "$0")"
exec node node_modules/@playwright/mcp/cli.js \
  --extension --no-tab-group \
  --executable-path "$PWD/chrome-launch.sh" \
  --host "$host_ip" --port 8931 \
  --allowed-hosts host.docker.internal:8931
