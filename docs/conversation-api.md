# 画像や文字を外部から送る

`POST /api/conversation/user` に JSON を送ると、ホーム画面と同じように本人の入力として記録されます。アプリ独自の認証はないため、自宅 LAN や Tailscale など、信頼できるネットワーク内で使ってください。

## 画像を返答なしで残す

`screenshot.png` を例にしています。別の端末から送る場合は、URL をサーバーのアドレスに置き換えてください。

```sh
image=$(base64 < screenshot.png | tr -d '\r\n')
curl -fsS http://localhost:8081/api/conversation/user \
  -H 'Content-Type: application/json' --data-binary @- <<EOF_JSON
{"text":"参考画像です","images":["data:image/png;base64,$image"],"model_should_respond":false}
EOF_JSON
```

- `model_should_respond: false` は履歴に残すだけです。あとから画像について質問できます。画像だけの場合は、`text` を空文字にできます。ホーム画面で画像だけを添付して送った場合も同じです。
- 返事が必要なら `true` にするか項目を省略し、`text` に質問を書きます。文字だけなら `images` は不要です。
- HTTP 202 は受付の確認であり、返答や処理が終わったことを示すものではありません。
