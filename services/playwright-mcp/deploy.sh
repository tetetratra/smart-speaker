#!/usr/bin/env bash
set -euo pipefail

service_dir="$(cd "$(dirname "$0")" && pwd)"
repo_dir="$(cd "$service_dir/../.." && pwd)"
env_file="${1:-"$repo_dir/.env"}"
remote="$(docker context inspect production --format '{{ (index .Endpoints "docker").Host }}')"
if [[ "$remote" != ssh://* ]]; then
  echo "Docker context 'production' の接続先は SSH 形式である必要があります。" >&2
  exit 1
fi

# .env 全体は転送しない。値を引数やログへ出さず、標準入力で SSH に渡す。
token_env="$(node --env-file="$env_file" -e '
  const token = process.env.PLAYWRIGHT_MCP_EXTENSION_TOKEN;
  if (!token) {
    console.error(".env に PLAYWRIGHT_MCP_EXTENSION_TOKEN を設定してください。");
    process.exit(1);
  }
  process.stdout.write("PLAYWRIGHT_MCP_EXTENSION_TOKEN=" + JSON.stringify(token));
')"
printf '%s\n' "$token_env" | ssh "$remote" '
  set -eu
  umask 077
  mkdir -p ~/.config/smart-speaker ~/.local/share/smart-speaker/playwright-mcp ~/.config/systemd/user
  cat > ~/.config/smart-speaker/playwright-mcp.env.tmp
  mv ~/.config/smart-speaker/playwright-mcp.env.tmp ~/.config/smart-speaker/playwright-mcp.env
'
unset token_env

COPYFILE_DISABLE=1 tar --no-xattrs -C "$service_dir" -cf - package.json start.sh playwright-mcp.service | \
  ssh "$remote" 'tar -C ~/.local/share/smart-speaker/playwright-mcp -xf -'

ssh "$remote" 'bash -s' <<'REMOTE'
set -euo pipefail
# 対話シェルを通さない SSH でも、mise で導入した Node を使えるようにする。
export PATH="$HOME/.local/share/mise/shims:$HOME/.local/bin:$PATH"
node_bin="$(dirname "$(node -p process.execPath)")"
export PATH="$node_bin:$PATH"
cd ~/.local/share/smart-speaker/playwright-mcp
npm install --omit=dev --ignore-scripts --no-audit --no-fund
chmod 700 start.sh
umask 077
printf 'PATH="%s:/usr/local/bin:/usr/bin:/bin"\n' "$node_bin" > ~/.config/smart-speaker/playwright-mcp-runtime.env
cp playwright-mcp.service ~/.config/systemd/user/smart-speaker-playwright-mcp.service
systemctl --user daemon-reload
systemctl --user enable smart-speaker-playwright-mcp.service
systemctl --user restart smart-speaker-playwright-mcp.service
systemctl --user --no-pager status smart-speaker-playwright-mcp.service
REMOTE
