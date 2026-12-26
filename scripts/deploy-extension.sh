#!/usr/bin/env bash
set -euo pipefail

if [[ $# != 2 || "$1" != ssh://* || "$2" != /* ]]; then
  echo "使い方: $0 ssh://user@host /path/to/installed-extension" >&2
  exit 1
fi
host="$1"
destination="$2"
cd "$(dirname "$0")/.."
npm run build:extension

# 読み込み済みのディレクトリをそのまま更新し、拡張ID・Chromeの設定を変更しない。
# マーカーは最後に同一ファイルシステム上でrenameする。途中のファイルを更新済みと誤認させない。
remote_script='set -euo pipefail
  dest="$1"
  test -f "$dest/manifest.json"
  test -f "$dest/worker.js"
  grep -Fq "スマートスピーカー" "$dest/manifest.json"
  stage=$(mktemp -d "$dest/.speaker-deploy.XXXXXX")
  trap '\''rm -rf -- "$stage"'\'' EXIT
  tar -xf - -C "$stage"
  test -s "$stage/build-info.json"
  mkdir -p "$dest/src"
  cp -R "$stage/src/." "$dest/src/"
  for f in manifest.json worker.js offscreen.html options.html options.js voice.js panel.js README.md; do
    mv -f -- "$stage/$f" "$dest/$f"
  done
  mv -f -- "$stage/build-info.json" "$dest/build-info.json"
  echo "Chrome拡張のファイルを更新しました: $dest"'
# SSH先のシェルでパスに含まれる空白や引用符を再解釈させない。
quote() { printf "'%s'" "${1//\'/\'\\\'\'}"; }
tar -C extensions/chrome -cf - manifest.json worker.js offscreen.html options.html options.js voice.js panel.js README.md src build-info.json \
  | ssh "$host" "bash -c $(quote "$remote_script") -- $(quote "$destination")"
