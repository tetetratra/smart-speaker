#!/bin/bash
# VOICEVOX Engine とアダプタを同じコンテナで動かす。
# どちらかが終了したら、もう片方も止めてコンテナを終了し、compose の restart で起動し直させる。
set -eu

# 元のイメージの entrypoint と同じく、Engine の README（利用規約）を表示する。
cat /opt/voicevox_engine/README.md > /dev/stderr

# Engine の待受先は Dockerfile の VV_HOST（127.0.0.1）で決まり、コンテナの外からは使えない。
gosu user /opt/voicevox_engine/run "$@" &
engine=$!
gosu user /usr/local/bin/tts-voicevox &
adapter=$!

# docker stop の SIGTERM を両方に伝える。
trap 'kill -TERM "$engine" "$adapter" 2>/dev/null' TERM INT

# wait -n は終了したプロセスの終了コードを返すので、set -e で後片付けの前に抜けないようにする。
set +e
wait -n
code=$?
kill -TERM "$engine" "$adapter" 2>/dev/null
wait
exit "$code"
