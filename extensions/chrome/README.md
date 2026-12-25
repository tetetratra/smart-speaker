# Chrome拡張

閲覧中のページに音声会話を追加します。ページの遷移やタブ終了で音声を切らないよう、WebRTC・再生は拡張のOffscreen Documentが担当します。接続先は同じリビジョンのsmart-speakerサーバーを使用してください。

## 導入

リポジトリのルートで実行します。

```sh
npm install
npm run build:extension
```

Chromeの `chrome://extensions` でデベロッパーモードを有効にし、「パッケージ化されていない拡張機能を読み込む」から、この `extensions/chrome` ディレクトリを選びます。

設定ページに本家アプリのURLを入力し、保存するとマイクの許可を求めます。音声接続は既定でONです。以後はChrome起動時に自動接続します。音声を停止するときは設定のチェックを外して保存します。ツールバーの拡張アイコンから設定を開けます。

ブラウザ操作は既定でOFFです。操作させたいChromeだけ、設定の「このChromeのブラウザ操作を許可する」をONにします。接続先とON/OFFはプロファイルのローカルストレージへ保存し、他のChromeには同期しません。

コードを変更した後はビルドし直し、拡張管理画面で再読み込みします。閲覧中のページも再読み込みすると、表示用スクリプトを更新できます。配布するJavaScriptはすべて拡張に同梱し、サーバーから実行コードを取得しません。

## 権限

| 権限 | 用途 |
| --- | --- |
| offscreen | タブから独立した音声と操作接続 |
| storage | 接続先とON/OFFの保存 |
| tabs | 同じタブでの移動、表示先の確認 |
| scripting | 許可されたブラウザ操作の実行 |
| alarms | Offscreenが失われた場合の毎分の復旧確認 |
| 全サイトへのアクセス | 各ページの会話表示、操作、ユーザーのツールバー操作を伴わない撮影 |

全サイトへのアクセスが必要なため、通常使いのChromeでは操作をOFFにしてください。ブラウザ操作がONなら、音声接続がOFFでも操作を受け付けます。ページの文章とスクリーンショットは、ブラウザ操作ツールを呼び出したときに指定したsmart-speakerサーバーへ送ります。接続先は、他の管理APIと同じく信頼したLANやTailscale内で運用してください。

## 操作範囲

| ツール | 動作 |
| --- | --- |
| browser_snapshot | 現在のページの文章と部品の参照を取得 |
| browser_click | 参照した部品のDOMクリック |
| browser_type | 入力欄の置き換えと任意のform送信 |
| browser_press_key | Tab・Shift+Tab・Enter・Space・PageDown・PageUp・Home・Endの既定操作 |
| browser_mouse_wheel | フォーカスのあるスクロール領域かページをスクロール |
| browser_navigate | 同じタブでHTTP(S)のURLへ移動 |
| browser_navigate_back | 同じタブの履歴を戻る |
| browser_take_screenshot | 表示領域を幅1440px以下のJPEGとしてAIへ返す |

操作対象は、操作ONで接続中のうち最新のChromeです。そこから通常ウィンドウのアクティブタブを選び、一回の操作中はそのタブに固定します。ツール定義は接続状態に関係なく固定です。対象がなければツール結果をエラーにします。

操作要求はブラウザ単位で直列化し、20秒を上限にします。切断・期限切れの操作を別のChromeへ振り替えません。期限内に結果を確認できない場合、すでに操作が実行された可能性があるため、自動再試行しません。無応答の接続はPingで最長約40秒以内に候補から外します。

参照は接続・document・URLに結び付きます。別のページへ移ったときや再接続後はsnapshotを読み直してください。ページを移動した直後の結果は読み込み完了を意味しません。次のsnapshotで確認します。

DOM操作はPlaywrightの完全な代替ではありません。OSやChromeのショートカット、信頼された入力イベントを要求するサイト、iframe内部、閉じたShadow DOM、canvasの部品は対象外です。キー操作を再現できない場合はエラーを返します。snapshotは文章6000文字・部品200個までです。パスワード欄の入力は扱いません。`chrome://`、Chrome Web Storeなど拡張から操作できないページもあります。新しいタブを指定する通常リンクは同じタブで開きますが、サイト独自のwindow.openまで抑止しません。

## 確認

```sh
npm test
npm run test:extension
npm run typecheck
npm run build:extension
go test ./internal/plugins/browser ./internal/wskeepalive ./internal/tools/execution ./internal/components/brain ./internal/components/wschat ./cmd/smart-speaker
```

実機では、設定保存後の会話、タブ移動・再読み込み・終了中の再生、Chrome再起動後の自動接続、音声OFFでの操作、操作OFFでの拒否、サーバー再起動後の復旧を確認します。複数Chromeでは最後に接続した方を操作することと、そのChromeを無効化すると残った接続へ切り替わることを確認します。

家アイコンは今のタブで本家アプリを開きます。本家で拡張を自動で隠しません。本家も音声接続するため、別の音声接続が生じます。将来予定している音声接続なしのホワイトボード画面は、今回の実装に含めていません。

Chrome自体やOSの終了中に音声を継続することはできません。ネットワーク断・サーバー再起動時は音声が途切れますが、1秒から30秒まで間隔を延ばして自動再接続を続けます。通常appの再試行回数の既定は変更していません。
