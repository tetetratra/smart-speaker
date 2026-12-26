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

デベロッパーモードはオンのままにします。初回にこの自動更新対応版へ移行するときは、従来どおりビルド済みのファイルを読み込み済みディレクトリに配置し、拡張管理画面で一度再読み込みします。以降は `npm run build:extension` で生成したファイルを配置すると、拡張が既存の毎分の復旧チェックでローカルの `build-info.json` を読み、ビルドIDが変わった場合だけ自動再読み込みします。読み込み済みタブには表示スクリプトを再注入するため、ページの再読み込みは不要です。更新中は音声・ブラウザ操作接続が一時切断されますが、自動で接続を再開します。設定は保持します。

本番サーバーと同じLinux端末に拡張を読み込んでいる場合は、`.env` に登録済みディレクトリの絶対パスを一度設定すれば、以降は通常の `./scripts/deploy.sh` だけで毎回拡張も更新します。

```dotenv
SMART_SPEAKER_CHROME_EXTENSION_DIR=/path/to/loaded-extension
```

拡張だけを更新する場合は `./scripts/deploy-extension.sh ssh://user@host /path/to/loaded-extension` を実行します。いずれもビルド情報はファイル配置の最後に更新します。配布するJavaScriptはすべて拡張に同梱し、サーバーから実行コードを取得しません。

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

家アイコンは今のタブで接続先の `/whiteboard`（ホワイトボード専用画面）を開きます。専用画面は音声接続しないため、拡張の音声会話をそのまま続けられます。

Chrome自体やOSの終了中に音声を継続することはできません。ネットワーク断・サーバー再起動時は音声が途切れますが、1秒から30秒まで間隔を延ばして自動再接続を続けます。通常appの再試行回数の既定は変更していません。
