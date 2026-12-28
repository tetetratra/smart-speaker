import { createVoiceSession } from '../../../web/src/features/conversation/voiceSession.ts';
import { initialSessionState, sessionReducer } from '../../../web/src/features/conversation/sessionReducer.ts';
import { createCameraCapture } from '../../../web/src/features/screencapture/capture.ts';
import { createSocket } from '../../../web/src/shared/socket.ts';
import { serverURL, setServer } from './backend.js';
import { speakerPanelState } from '../../../web/src/features/conversation/speakerPanel.ts';
let session;
let control;
let controlIdentity;
let current = {};
let camera;
let cameraStatus = 'off';
let cameraAttempted = false;
let cameraGeneration = 0;
let state = initialSessionState();
let wake;
let theme = 'light';
let bubbleTimer;
const retryDelay = attempt => Math.min(30_000, 1000 * 2 ** Math.min(attempt - 1, 5));
const gains = { mute: 0, quiet: 0.3, low: 0.6, normal: 1, boost: 1.5 };
function connectionState() {
  return { serverURL:current.serverURL, audioConnection:state.audioConnection, connection:state.connection,
    browserReady:!!controlIdentity, cameraStatus };
}
function publish(waitForCameraRelease = false) {
  return chrome.runtime.sendMessage({ target: 'speaker-worker', action: 'state', waitForCameraRelease, state: {
    ...speakerPanelState(current.voiceEnabled ? state : initialSessionState(), wake, theme), ...connectionState(),
  } }).catch(console.error);
}
function update(event) {
  state = sessionReducer(state, { ...event, receivedAt:Date.now() });
  clearTimeout(bubbleTimer);
  const delay = state.bubbleExpiresAt === undefined ? undefined : Math.max(0, state.bubbleExpiresAt - Date.now());
  const bubble = state;
  if (delay !== undefined) bubbleTimer = setTimeout(() => update({ type: 'bubble_timeout', bubble }), delay);
  publish();
}
function stopCamera() {
  cameraGeneration++;
  camera?.stop();
  cameraAttempted = false;
  cameraStatus = 'off';
}
async function startCamera() {
  if (!current.cameraEnabled || state.connection !== 'online' || cameraAttempted) return;
  cameraAttempted = true;
  const generation = ++cameraGeneration;
  // 同じChromeのページに取得を始めることを先に通知して、ページ側のカメラを止めてもらう。
  // 通知はあくまで抑止用であり、取得は既存の明示設定とブラウザ権限を満たした場合だけ行う。
  cameraStatus = 'starting';
  const response = await publish(true);
  if (generation !== cameraGeneration || !current.cameraEnabled || state.connection !== 'online') return;
  if (response?.result?.cameraReleased !== true) {
    cameraStatus = 'error';
    void publish();
    return;
  }
  await camera?.startAuthorized();
}
function configure(config, retryCamera = false) {
  const moved = current.serverURL !== config.serverURL || current.deviceKey !== config.deviceKey;
  const shouldConnect = config.voiceEnabled || config.cameraEnabled;
  if (moved || !shouldConnect) {
    session?.disconnect();
    session = undefined;
    camera = undefined;
    wake = undefined;
    update({ type: 'disconnected' });
  }
  if (moved || !config.browserEnabled) { control?.close(); control = undefined; controlIdentity = undefined; }
  if (moved || !config.cameraEnabled) stopCamera();
  current = config;
  setServer(config.serverURL);
  if (shouldConnect && !session) {
    camera = createCameraCapture(message => session?.send(message), status => {
      cameraStatus = status;
      publish();
    }, false);
    session = createVoiceSession({ initialVolume: 0.6, frontendVersion: '', retryDelay, deviceKey: config.deviceKey,
      audioSource: config.voiceEnabled ? 'local' : 'disabled',
      onVersionMismatch() {}, onEvent(event) {
        update(event);
        if (event.type === 'open') {
          if (current.voiceEnabled) void fetch(new URL('/api/wake-mode/wake', serverURL), { method: 'POST' }).catch(console.error);
          void startCamera();
        }
      },
      onConnectionEnd: stopCamera,
      onRawMessage(message) {
        camera?.handle(message);
        if (message?.type === 'playback_volume' && Object.hasOwn(gains, message.level)) session?.setVolume(gains[message.level]);
        if (message?.type === 'theme') { theme = message.mode; publish(); }
        if (message?.type === 'wake_mode') { wake = message; publish(); }
      },
    });
    session.connect();
  } else if (session) {
    // 設定画面から保存された本人操作でだけ、失敗した共有を再試行できる。
    if (retryCamera && config.cameraEnabled && !['starting', 'on'].includes(cameraStatus)) cameraAttempted = false;
    session.setAudioSource(config.voiceEnabled ? 'local' : 'disabled');
    void startCamera();
  }
  if (config.browserEnabled && !control) {
    const url = new URL('/ws/browser', serverURL);
    url.protocol = url.protocol === 'https:' ? 'wss:' : 'ws:';
    url.searchParams.set('device_key',config.deviceKey);
    const socket = createSocket(url.href, { retryDelay, onClose() { controlIdentity = undefined; publish(); }, onMessage(request) {
      if (request.type === 'browser_ready') { controlIdentity = request.connection; publish(); return; }
      if (request.type !== 'browser_request') return;
      void chrome.runtime.sendMessage({ target: 'speaker-worker', action: 'browser', request: { ...request, serverURL:config.serverURL } })
        .then(response => socket.send({ type: 'browser_result', id: request.id, result: response.result, error: response.error }),
          error => socket.send({ type: 'browser_result', id: request.id, error: error.message }));
    } });
    control = socket;
  }
  publish();
}
chrome.runtime.onMessage.addListener((message, sender, respond) => {
  if (message?.target !== 'speaker-offscreen' || sender.id !== chrome.runtime.id || (sender.url && sender.url !== chrome.runtime.getURL('worker.js'))) return;
  if (message.action === 'snapshot') { respond(connectionState()); return; }
  if (message.action === 'validate') { respond({ valid: current.browserEnabled && message.connection === controlIdentity }); return; }
  try { configure(message.config, message.retryCamera === true); respond({}); } catch (error) { respond({ error: error.message }); }
});
