# Chrome拡張

閲覧中のページに音声会話を追加します。ページの遷移やタブ終了で音声を切らないよう、WebRTC・再生と許可されたカメラは拡張のOffscreen Documentが担当します。接続先は同じリビジョンのsmart-speakerサーバーを使用してください。

## Linuxで署名版を自動更新する

自己ホスト版はLinuxのChromeで使用できます。デプロイ元の `.env` に、既存アプリを開けるHTTPSオリジンを一度指定します。

```dotenv
SMART_SPEAKER_EXTENSION_ORIGIN=https://speaker.example.com
```

通常の `./scripts/deploy.sh` で、変更のある拡張をChrome標準のパッカーで署名し、サーバーの既存のWeb配信に含めます。デプロイ元にGoogle ChromeとNode.jsが必要です。署名鍵は初回に `~/.config/smart-speaker/chrome-extension.pem` に生成されます（既存の鍵の場所は `SMART_SPEAKER_EXTENSION_SIGNING_KEY` で指定可）。鍵は公開せずバックアップしてください。配布済みの拡張と同じ鍵を使い続けます。

初回だけ、配布物の `https://speaker.example.com/chrome-extension/version.json` で `id` を確認し、同じディレクトリの `<id>.json` をLinux端末へダウンロードします。このJSONを `/opt/google/chrome/extensions/<id>.json` または `/usr/share/google-chrome/extensions/<id>.json` に配置してChromeを起動すると、Chromeが署名済みCRXをインストールします（[Chrome公式のインストール方法](https://developer.chrome.com/docs/extensions/how-to/distribute/install-extensions)）。既存のパッケージ化されていない拡張とはIDが異なるため、古い拡張を無効化し、新しい拡張に接続先とマイク許可を設定します。

以降はサーバーをデプロイするだけです。Chrome標準の自動更新に加え、拡張は既存の毎分の復旧チェックで新版がある場合だけ更新確認を要求します。Chromeの更新頻度制限により即時反映されない場合もあります。更新が準備されると自動再読み込みし、既存タブへ表示を再注入します。閲覧中のページは再読み込みしません。音声・操作接続は一時切断され、自動再接続します。変更がなければ同じ配信版を使います。

Windows/macOSの通常のChromeはWeb Store外の自己ホスト配布に対応しないため、この方式の対象外です。配布先URLは公開後は変えないでください。

## 開発用の読み込み（パッケージ化されていない拡張）

リポジトリのルートで実行します。

```sh
npm install
npm run build:extension
```

Chromeの `chrome://extensions` でデベロッパーモードを有効にし、「パッケージ化されていない拡張機能を読み込む」から、この `extensions/chrome` ディレクトリを選びます。

設定ページに本家アプリのURLを入力し、保存するとマイクの許可を求めます。音声接続は既定でONです。以後はChrome起動時に自動接続します。音声を停止するときは設定のチェックを外して保存します。ツールバーの拡張アイコンから設定を開けます。

カメラ共有は既定でOFFです。設定で「このChromeのカメラ共有を許可する」をONにし、必要ならChromeのカメラ許可を行います。音声接続はアプリ用途固定で、カメラの許可は独立して設定できます。本人が撮影を依頼したときだけ既存のカメラ取得経路で静止画を送ります。背面の向きを指定できる機器では背面、向きの情報がない外付けカメラでは既定の映像入力を使います。Chromeの許可が失効した場合は自動で許可を求め直しません。同じChromeのWeb側で共有中なら拡張側へ引き継ぎ、Webの設定画面でカメラは拡張が担当していると表示します。

ブラウザ操作は既定でOFFです。操作させたいChromeだけ、設定の「このChromeのブラウザ操作を許可する」をONにします。接続先とON/OFFはプロファイルのローカルストレージへ保存し、他のChromeには同期しません。

コードを変更した後はビルドし直し、拡張管理画面で再読み込みします。閲覧中のページも再読み込みすると、表示用スクリプトを更新できます。拡張権限を持つJavaScriptはすべて同梱します。全画面表示では接続先の通常のWeb UIを拡張のフレーム内に読み込みます（拡張権限は与えません）。

## 権限

| 権限 | 用途 |
| --- | --- |
| offscreen | タブから独立した音声、カメラと操作接続 |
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

操作対象は、設定画面で選択した操作ONの接続中Chromeです。自動選択時は最新接続を使います。選択中の端末が利用できなくなると自動に戻ります。音声接続とブラウザ操作接続は拡張の端末キーで同じ端末として登録します。そこから通常ウィンドウのアクティブタブを選び、一回の操作中はそのタブに固定します。ツール定義は接続状態に関係なく固定です。対象がなければツール結果をエラーにします。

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

歯車は設定画面、家はアプリ画面を元のタブの上に開きます。地球儀アイコンで全画面表示を閉じ、元のタブに戻れます。URLやページの入力は変更しません。家の操作は既存の音声端末選択・半覚醒にも使用します。

同じサーバーのページを開いたときは拡張が表示を引き継ぎ、元のWebアプリを停止します。全画面用フレーム内のWeb UIは画面通知とHTTP APIだけを使い、音声・カメラは既存のOffscreenが担当します。端末は既存の端末キーで同じものとして扱います。拡張の表示が失われたときは通常のWebアプリへ戻ります。

Chrome自体やOSの終了中に音声を継続することはできません。ネットワーク断・サーバー再起動時は音声が途切れますが、1秒から30秒まで間隔を延ばして自動再接続を続けます。通常アプリ側も画面用WebSocketは1秒から30秒まで間隔を延ばし再接続を続け、音声側は従来の再試行上限を維持します。
