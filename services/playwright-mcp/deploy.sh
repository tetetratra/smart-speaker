#!/usr/bin/env bash
set -euo pipefail

service_dir="$(cd "$(dirname "$0")" && pwd)"
repo_dir="$(cd "$service_dir/../.." && pwd)"
env_file="${1:-"$repo_dir/.env"}"
# Chrome と同じユーザーで MCP を動かすホストへ、導入元の設定と起動ファイルを SSH で配置する。
# 接続先の指定を重複させないため、既存の Docker context の SSH 接続先を使う。
remote="$(docker context inspect production --format '{{ (index .Endpoints "docker").Host }}')"
if [[ "$remote" != ssh://* ]]; then
  echo "Docker context 'production' の接続先は SSH 形式である必要があります。" >&2
  exit 1
fi

# .env を設定元にするため、同名の環境変数が優先される --env-file は使わない。
# ファイルから必要な値だけを読み、引数やログへ出さずに SSH の標準入力へ渡す。
token_env="$(node --input-type=module -e '
  import { readFileSync } from "node:fs";
  import { parseEnv } from "node:util";
  const token = parseEnv(readFileSync(process.argv[1], "utf8")).PLAYWRIGHT_MCP_EXTENSION_TOKEN;
  if (!token) {
    console.error(".env に PLAYWRIGHT_MCP_EXTENSION_TOKEN を設定してください。");
    process.exit(1);
  }
  process.stdout.write("PLAYWRIGHT_MCP_EXTENSION_TOKEN=" + JSON.stringify(token));
' "$env_file")"
printf '%s\n' "$token_env" | ssh "$remote" '
  set -eu
  umask 077
  mkdir -p ~/.config/smart-speaker ~/.local/share/smart-speaker/playwright-mcp ~/.config/systemd/user
  cat > ~/.config/smart-speaker/playwright-mcp.env.tmp
  mv ~/.config/smart-speaker/playwright-mcp.env.tmp ~/.config/smart-speaker/playwright-mcp.env
'
unset token_env

COPYFILE_DISABLE=1 tar --no-xattrs -C "$service_dir" -cf - package.json start.sh chrome-launch.sh playwright-mcp.service | \
  ssh "$remote" 'tar -C ~/.local/share/smart-speaker/playwright-mcp -xf -'

ssh "$remote" 'bash -s' <<'REMOTE'
set -euo pipefail
# SSH の PATH で解決した Node を常駐時も使う。見つからなければ導入を止める。
node_path="$(node -p process.execPath)"
node_bin="$(dirname "$node_path")"
export PATH="$node_bin:$PATH"
cd ~/.local/share/smart-speaker/playwright-mcp
npm install --omit=dev --ignore-scripts --no-audit --no-fund
chmod 700 start.sh chrome-launch.sh
umask 077
printf 'PATH="%s:/usr/local/bin:/usr/bin:/bin"\n' "$node_bin" > ~/.config/smart-speaker/playwright-mcp-runtime.env
cp playwright-mcp.service ~/.config/systemd/user/smart-speaker-playwright-mcp.service
systemctl --user daemon-reload
systemctl --user enable smart-speaker-playwright-mcp.service
systemctl --user restart smart-speaker-playwright-mcp.service
systemctl --user --no-pager status smart-speaker-playwright-mcp.service
REMOTE
