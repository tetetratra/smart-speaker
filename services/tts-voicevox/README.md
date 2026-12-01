# tts-voicevox

smart-speaker の音声合成を [VOICEVOX Engine](https://github.com/VOICEVOX/voicevox_engine) で行うアダプタです。
VOICEVOX Engine の公式イメージ（`voicevox/voicevox_engine:cpu-0.26.0`）にアダプタを載せ、同じコンテナで動かします。
Engine はコンテナの中（127.0.0.1:50021）でだけ待ち受け、外からはアダプタ（8080番）だけを使います。
どちらかが終了するとコンテナごと終了し、docker compose の `restart` で起動し直します。

## 使い方

サーバーの `config.yaml` の `tts.providers` に URL を書きます。

```yaml
tts:
  providers:
    - id: "voicevox"
      label: "VOICEVOX"
      url: "http://tts-voicevox:8080/tts?speaker=1"
      credit: "VOICEVOX:ずんだもん"
```

URL のクエリで声を指定します。

| クエリ | 内容 | 既定 |
| --- | --- | --- |
| `speaker` | スタイルID。Engine の `GET /speakers` が返す各スタイルの `id` | `1`（ずんだもん） |
| `speed` | 話速（`speedScale`）。正の数 | Engine の既定（1.0） |

同じコンテナの別の声を、`speaker` を変えた別の項目として並べることもできます。
VOICEVOX と各キャラクターの利用規約がクレジット表記を求めるので、`credit` には `speaker` の話者に合わせて「VOICEVOX:話者名」を書きます。

Engine はコンテナの外から使えないので、スタイルIDは公式のイメージを単体で起動して調べます。

```bash
docker run --rm -p 127.0.0.1:50021:50021 voicevox/voicevox_engine:cpu-0.26.0
```

```bash
curl -s http://127.0.0.1:50021/speakers
```

## 設定（環境変数）

| 名前 | 内容 | 既定 |
| --- | --- | --- |
| `PORT` | アダプタの待受ポート | `8080` |
| `VOICEVOX_ENGINE_URL` | Engine の URL | `http://127.0.0.1:50021` |
