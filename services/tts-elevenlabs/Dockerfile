# ビルドコンテキストはリポジトリのルート（docker-compose.yml を参照）。
# アダプタは標準ライブラリだけで書いているので、go.mod と自分のディレクトリだけでビルドできる。
FROM golang:1.25-bookworm AS build
WORKDIR /src
COPY go.mod ./
COPY services/tts-elevenlabs ./services/tts-elevenlabs
RUN CGO_ENABLED=0 go build -o /out/tts-elevenlabs ./services/tts-elevenlabs

# HTTPS で ElevenLabs へつなぐだけなので、CA 証明書入りの最小のイメージにする。
FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/tts-elevenlabs /tts-elevenlabs
EXPOSE 8080
ENTRYPOINT ["/tts-elevenlabs"]
