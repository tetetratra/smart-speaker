#!/usr/bin/env bash
set -euo pipefail

# MCP のプロファイル指定と接続 URL を保ったまま、デバッグ接続の通知バーだけを非表示にする。
exec google-chrome --silent-debugger-extension-api "$@"
