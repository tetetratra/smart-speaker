# ビルドコンテキストはリポジトリのルート（docker-compose.yml を参照）。
# アダプタは標準ライブラリだけで書いているので、go.mod と自分のディレクトリだけでビルドできる。
FROM golang:1.25-bookworm AS build
WORKDIR /src
COPY go.mod ./
COPY services/tts-voicevox ./services/tts-voicevox
RUN CGO_ENABLED=0 go build -o /out/tts-voicevox ./services/tts-voicevox

FROM voicevox/voicevox_engine:cpu-0.26.0
# 元のイメージは 0.0.0.0 で待ち受ける。Engine はアダプタからだけ使うので、コンテナの外へは出さない。
ENV VV_HOST=127.0.0.1
COPY --from=build /out/tts-voicevox /usr/local/bin/tts-voicevox
COPY services/tts-voicevox/entrypoint.sh /usr/local/bin/tts-voicevox-entrypoint.sh
EXPOSE 8080
ENTRYPOINT ["/usr/local/bin/tts-voicevox-entrypoint.sh"]
