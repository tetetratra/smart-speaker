#!/usr/bin/env bash
set -euo pipefail

service_dir="$(cd "$(dirname "$0")" && pwd)"
# Chrome と同じユーザーで MCP を動かすホストへ、導入元の設定と起動ファイルを SSH で配置する。
# 接続先の指定を重複させないため、既存の Docker context の SSH 接続先を使う。
remote="$(docker context inspect production --format '{{ (index .Endpoints "docker").Host }}')"
if [[ "$remote" != ssh://* ]]; then
  echo "Docker context 'production' の接続先は SSH 形式である必要があります。" >&2
  exit 1
fi

ssh "$remote" 'mkdir -p ~/.config/smart-speaker ~/.local/share/smart-speaker/playwright-mcp ~/.config/systemd/user'

COPYFILE_DISABLE=1 tar --no-xattrs -C "$service_dir" -cf - package.json start.sh keeper.py playwright-mcp.service playwright-mcp-keeper.service | \
  ssh "$remote" 'tar -C ~/.local/share/smart-speaker/playwright-mcp -xf -'

ssh "$remote" 'bash -s' <<'REMOTE'
set -euo pipefail
# SSH の PATH で解決した Node を常駐時も使う。見つからなければ導入を止める。
node_path="$(node -p process.execPath)"
node_bin="$(dirname "$node_path")"
export PATH="$node_bin:$PATH"
cd ~/.local/share/smart-speaker/playwright-mcp
npm install --omit=dev --ignore-scripts --no-audit --no-fund
chmod 700 start.sh
umask 077
printf 'PATH="%s:/usr/local/bin:/usr/bin:/bin"\n' "$node_bin" > ~/.config/smart-speaker/playwright-mcp-runtime.env
cp playwright-mcp.service ~/.config/systemd/user/smart-speaker-playwright-mcp.service
cp playwright-mcp-keeper.service ~/.config/systemd/user/smart-speaker-playwright-mcp-keeper.service
systemctl --user daemon-reload
systemctl --user enable smart-speaker-playwright-mcp.service smart-speaker-playwright-mcp-keeper.service
systemctl --user restart smart-speaker-playwright-mcp.service
systemctl --user --no-pager status smart-speaker-playwright-mcp.service
REMOTE
