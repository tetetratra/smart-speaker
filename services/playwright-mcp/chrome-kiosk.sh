#!/usr/bin/env bash
set -euo pipefail

# 拡張機能への接続 URL とプロファイル指定は MCP から受け取り、Chrome の起動にキオスク指定を加える。
exec google-chrome --kiosk "$@"
