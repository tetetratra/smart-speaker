import { test } from 'node:test';
import assert from 'node:assert/strict';
import { readFile } from 'node:fs/promises';
import { runInNewContext } from 'node:vm';

test('カメラだけの拡張は既存のWebSocketで動き、取得要求と結果を既存の共有処理へ渡す', async () => {
  const source = (await readFile(new URL('./offscreen.js', import.meta.url), 'utf8')).replace(/^import .*\n/gm, '');
  const sessions = [], cameras = [], notices = [], fetches = [];
  let onMessage; let cameraReleased = true;
  let permissionState = 'granted', acquisitionFails = false;
  const timers = new Map(); let nextTimer = 0;
  const timerDelays = () => [...timers.values()].map(timer => timer.delay);
  const advance = () => {
    assert.equal(timers.size, 1);
    const [id, timer] = timers.entries().next().value;
    timers.delete(id); timer.fn();
  };
  const sandbox = {
    chrome: { runtime: { id: 'id', getURL: path => 'chrome-extension://id/' + path,
      onMessage: { addListener: fn => onMessage = fn }, sendMessage: async message => { notices.push(message.state); return { result: { cameraReleased } }; } } },
    console, URL, Date,
    setTimeout(fn, delay) { const id = ++nextTimer; timers.set(id, { fn, delay }); return id; },
    clearTimeout(id) { timers.delete(id); },
    cameraPermission: async () => ({ state: permissionState }),
    initialSessionState: () => ({ connection: 'offline', audioConnection: 'offline' }),
    sessionReducer: (state, event) => ({ ...state, connection: ({ connecting: 'connecting', open: 'online', closed: 'offline', disconnected: 'offline' })[event.type] ?? state.connection }),
    speakerPanelState: () => ({}), setServer(url) { sandbox.serverURL = url; }, fetch: async url => { fetches.push(url.href); },
    createVoiceSession(options) {
      const session = { options, sent: [], connect() { options.onConnectionEnd(); options.onEvent({ type: 'connecting' }); },
        disconnect() { options.onConnectionEnd(); options.onEvent({ type: 'disconnected' }); },
        send(message) { this.sent.push(message); }, setAudioSource() {} };
      sessions.push(session); return session;
    },
    createCameraCapture(send, onStatus, persistTabIntent) {
      assert.equal(persistTabIntent, false);
      const camera = { started: 0, stopped: 0, handled: [], async startAuthorized() {
        this.started++;
        if (acquisitionFails) { onStatus('error'); return; }
        onStatus('on'); send({ type: 'camera_capture_permission', enabled: true });
      }, stop() { this.stopped++; onStatus('off'); }, handle(message) { this.handled.push(message); } };
      cameras.push(camera); return camera;
    },
    createSocket: () => assert.fail('ブラウザ操作の接続は不要'),
  };
  runInNewContext(source, sandbox);
  const call = (data, sender = { id: 'id', url: 'chrome-extension://id/worker.js' }) => new Promise(resolve => onMessage({ target: 'speaker-offscreen', ...data }, sender, resolve));
  const configure = config => call({ config });
  const snapshot = () => call({ action: 'snapshot' });
  const flush = () => new Promise(resolve => setImmediate(resolve));
  const config = { serverURL: 'https://fixture.test', deviceKey: 'fixture', voiceEnabled: false, browserEnabled: false, cameraEnabled: true };
  await configure(config);
  assert.equal(sessions.length, 1);
  assert.equal(sessions[0].options.audioSource, 'disabled');
  assert.equal(cameras[0].started, 0, '接続前には取得しない');
  sessions[0].options.onEvent({ type: 'open' });
  await flush();
  assert.equal(cameras[0].started, 1);
  assert.equal((await snapshot()).cameraStatus, 'on');
  assert.equal(fetches.length, 0, 'カメラのみで起床通知をしない');
  assert.ok(notices.some(notice => notice?.cameraStatus === 'starting'));
  assert.deepEqual(sessions[0].sent.map(message => message.type), ['camera_capture_permission']);
  sessions[0].options.onRawMessage({ type: 'camera_capture_request', request_id: 'one' });
  assert.equal(cameras[0].handled.at(-1).type, 'camera_capture_request');
  await configure(config);
  await flush();
  assert.equal(cameras[0].started, 1, '定期設定確認では取り直さない');
  sessions[0].options.onConnectionEnd();
  sessions[0].options.onEvent({ type: 'closed' });
  assert.equal((await snapshot()).cameraStatus, 'off');
  sessions[0].options.onEvent({ type: 'open' });
  await flush();
  assert.equal(cameras[0].started, 2, '同じ明示設定で接続が戻れば許可済み開始を試みる');
  // 開始通知直後にOFFにされた場合は取り直さない。
  sessions[0].options.onConnectionEnd();
  sessions[0].options.onEvent({ type: 'closed' });
  sessions[0].options.onEvent({ type: 'open' });
  await configure({ ...config, cameraEnabled: false });
  await flush();
  assert.equal((await snapshot()).cameraStatus, 'off');
  assert.equal((await snapshot()).connection, 'offline');
  assert.equal(cameras[0].started, 2);
  cameraReleased = false;
  await configure(config);
  sessions[1].options.onEvent({ type:'open' });
  await flush();
  assert.equal(cameras[1].started, 0, 'ページの解放未確認なら取得しない');
  assert.equal((await snapshot()).cameraStatus, 'error');
  assert.deepEqual(timerDelays(), [1000]);
  await configure(config);
  await flush();
  assert.equal(cameras[1].started, 0, '定期確認では予定済みの再試行を前倒ししない');
  assert.deepEqual(timerDelays(), [1000]);
  // デプロイとページのリロードが重なり、解放確認が何度か失敗してから復帰する。
  for (const delay of [2000, 4000, 8000, 16000, 30000, 30000]) {
    advance(); await flush();
    assert.equal(cameras[1].started, 0);
    assert.deepEqual(timerDelays(), [delay]);
  }
  cameraReleased = true; acquisitionFails = true;
  advance(); await flush();
  assert.equal(cameras[1].started, 1, '解放を確認するまではカメラを開かない');
  assert.deepEqual(timerDelays(), [30000]);
  acquisitionFails = false;
  advance(); await flush();
  assert.equal(cameras[1].started, 2, '一時的な取得失敗も復帰する');
  assert.equal((await snapshot()).cameraStatus, 'on');
  assert.deepEqual(timerDelays(), []);

  // 切断後は再び1秒から。再試行前に許可が失効した場合は取得も再試行もしない。
  sessions[1].options.onConnectionEnd();
  sessions[1].options.onEvent({ type:'closed' });
  sessions[1].options.onEvent({ type:'open' });
  acquisitionFails = true;
  await flush();
  assert.deepEqual(timerDelays(), [1000]);
  permissionState = 'denied';
  advance(); await flush();
  assert.equal(cameras[1].started, 3);
  assert.equal((await snapshot()).cameraStatus, 'off');
  assert.deepEqual(timerDelays(), []);
  await configure(config); await flush();
  assert.equal(cameras[1].started, 3, '定期確認で権限を勝手に取り直さない');

  permissionState = 'granted'; cameraReleased = false;
  await call({ config, retryCamera: true }); await flush();
  assert.deepEqual(timerDelays(), [1000]);
  advance(); await flush();
  assert.deepEqual(timerDelays(), [2000]);
  await call({ config, retryCamera: true }); await flush();
  assert.deepEqual(timerDelays(), [1000], '明示保存で予約を上書きし、待ち時間をリセットする');
  // 失敗が続く場合は初回に加え最大10回だけ再試行する。
  for (let n = 0; n < 10; n++) {
    assert.deepEqual(timerDelays(), [Math.min(30000, 1000 * 2 ** n)]);
    advance(); await flush();
  }
  assert.deepEqual(timerDelays(), [], '10回失敗したら停止');
  await configure(config); await flush();
  assert.deepEqual(timerDelays(), [], '定期設定確認でも再開しない');
  assert.equal((await snapshot()).cameraStatus, 'error');
  await call({ config, retryCamera: true }); await flush();
  assert.deepEqual(timerDelays(), [1000]);
  sessions[1].options.onConnectionEnd();
  sessions[1].options.onEvent({ type:'closed' });
  assert.deepEqual(timerDelays(), [], '切断で予約を取り消す');
  sessions[1].options.onEvent({ type:'open' }); await flush();
  assert.deepEqual(timerDelays(), [1000]);
  await configure({ ...config, cameraEnabled:false }); await flush();
  assert.deepEqual(timerDelays(), [], '明示OFFで予約を取り消す');
  assert.equal(cameras[1].started, 3);
});
