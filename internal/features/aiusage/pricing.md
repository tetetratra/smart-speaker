# OpenAIの料金表

単価の確認日：2026-12-20。出典は [OpenAI Pricingの全表](https://developers.openai.com/api/docs/pricing.md) と [モデル一覧](https://developers.openai.com/api/docs/models/all)。
計算に用いる単価は [prices.go](prices.go) に置く。対象は、グローバルの公式APIを使うStandardリクエストのうち、ResponsesまたはRealtimeで必要なトークン内訳を取得できるもの。税込額・請求額ではない。

モデルIDは完全一致で照合する。個別のモデル文書で確認した稼働・廃止予告中のスナップショットだけを対応表に載せる。古いIDのうちすでに停止したもの、ベンダー独自のID、中継先、料金の対象外の処理は推定しない。
Standardの単価更新時は版を変える。公開資料を起動時に読みに行かず、保存済み金額を再計算しない。
Fast、Ultrafast、Batch、Flex、割引付きバックグラウンド、リージョン別・FedRAMP等の料率と、検索・コンテナなどの追加料金は適用しない。

## 公開単価はあるが、現在の画面では推定しないもの

下表は課金の単位を区別するための参照用。利用量の計測・金額の加算には使わない。

| 系統 | 公開モデル | 公式Standard（USD） |
| --- | --- | --- |
| 双方向音声 | gpt-live-1.2 | 音声 0.05／分、映像あり 0.07／分、待機 0.02／分。別のモデル・ツール呼び出しは別料金 |
| 双方向音声 | gpt-live-1.1、gpt-live-1 | 音声 0.05／分、待機 0.02／分 |
| 翻訳・文字起こし | gpt-realtime-translate、gpt-live-transcribe、gpt-realtime-whisper、gpt-transcribe、whisper-1 | それぞれ 0.034、0.017、0.017、0.0045、0.006／分 |
| 文字起こし | gpt-4o-transcribe、gpt-4o-transcribe-diarize | 音声入力 6、文字入力 2.50、文字出力 10／100万トークン。参考 0.006／分 |
| 文字起こし | gpt-4o-mini-transcribe | 音声入力 3、文字入力 1.25、文字出力 5／100万トークン。参考 0.003／分 |
| 音声会話（Chat Completions） | gpt-audio-1.5、gpt-audio | 音声入出力 32／64、文字入出力 2.50／10（各100万トークン） |
| 音声会話（Chat Completions） | gpt-audio-mini | 音声入出力 10／20、文字入出力 0.60／2.40（各100万トークン） |
| 音声合成 | gpt-4o-mini-tts | 文字入力 0.60、音声出力 12／100万トークン |
| 音声合成 | tts-1、tts-1-hd | それぞれ 15、30／100万文字 |
| 画像生成・編集 | gpt-image-2.6-sunburst、gpt-image-2.6-flare、gpt-image-2.5-sunburst、gpt-image-2.5-flare、gpt-image-2 | 画像の入力／キャッシュ／出力は 8／2／30、文字入力／キャッシュは 5／1.25（各100万トークン）。キャッシュの適用条件は公式表を参照 |
| 検索（Chat Completions） | gpt-5-search-api | 入力／キャッシュ／出力 1.25／0.125／10（各100万トークン）。検索の呼び出し料金は別 |
| 埋め込み | text-embedding-3-small、text-embedding-3-large、text-embedding-ada-002 | それぞれ 0.02、0.13、0.10／100万入力トークン |
| モデレーション | omni-moderation-latest | 無料 |

特殊な音声入力（GPT-6.3 AstraのAudio understanding）は、文字・画像の入力と同一単価ではない。
Fine-tuningの訓練および専用モデルの推論、Open Weightモデルのホスティングもこの画面の計測対象外。
