# tts-elevenlabs

smart-speaker の音声合成を [ElevenLabs](https://elevenlabs.io/) で行うアダプタです。
ElevenLabs の `pcm_24000` 形式で受け取った音声に WAV のヘッダを付けて返します。

## 使い方

1. `.env` に `ELEVENLABS_API_KEY` を書きます。docker compose がこのコンテナにだけ渡します。
2. サーバーの `config.yaml` の `tts.providers` に URL を書きます。

```yaml
tts:
  providers:
    - id: "elevenlabs"
      label: "ElevenLabs"
      url: "http://tts-elevenlabs:8080/tts?voice_id=<voice ID>"
```

URL のクエリで声とモデルを指定します。

| クエリ | 内容 | 既定 |
| --- | --- | --- |
| `voice_id` | ElevenLabs の voice ID（必須） | なし |
| `model` | モデル | `eleven_v3` |

APIキーが無くてもコンテナは起動し、読み上げを頼まれたときにエラーを返します。

## 設定（環境変数）

| 名前 | 内容 | 既定 |
| --- | --- | --- |
| `ELEVENLABS_API_KEY` | ElevenLabs の APIキー | なし |
| `PORT` | アダプタの待受ポート | `8080` |
