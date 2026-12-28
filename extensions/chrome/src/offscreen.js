import { createVoiceSession } from '../../../web/src/features/conversation/voiceSession.ts';
import { initialSessionState, sessionReducer } from '../../../web/src/features/conversation/sessionReducer.ts';
import { createSocket } from '../../../web/src/shared/socket.ts';
import { serverURL, setServer } from './backend.js';
import { speakerPanelState } from '../../../web/src/features/conversation/speakerPanel.ts';
let session;
let control;
let controlIdentity;
let current = {};
let state = initialSessionState();
let wake;
let theme = 'light';
let bubbleTimer;
const retryDelay = attempt => Math.min(30_000, 1000 * 2 ** Math.min(attempt - 1, 5));
const gains = { mute: 0, quiet: 0.3, low: 0.6, normal: 1, boost: 1.5 };
function audioState() {
  return { serverURL:current.serverURL, audioConnection:state.audioConnection };
}
function publish() {
  void chrome.runtime.sendMessage({ target: 'speaker-worker', action: 'state', state: {
    ...speakerPanelState(state, wake, theme), ...audioState(),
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
function configure(config) {
  const moved = current.serverURL !== config.serverURL || current.deviceKey !== config.deviceKey;
  if (moved || !config.voiceEnabled) {
    session?.disconnect();
    session = undefined;
    wake = undefined;
    update({ type: 'disconnected' });
  }
  if (moved || !config.browserEnabled) { control?.close(); control = undefined; controlIdentity = undefined; }
  current = config;
  setServer(config.serverURL);
  if (config.voiceEnabled && !session) {
    session = createVoiceSession({ initialVolume: 0.6, frontendVersion: '', retryDelay, deviceKey: config.deviceKey,
      onVersionMismatch() {}, onEvent(event) {
        update(event);
        if (event.type === 'open') void fetch(new URL('/api/wake-mode/wake', serverURL), { method: 'POST' }).catch(console.error);
      },
      onRawMessage(message) {
        if (message?.type === 'playback_volume' && Object.hasOwn(gains, message.level)) session?.setVolume(gains[message.level]);
        if (message?.type === 'theme') { theme = message.mode; publish(); }
        if (message?.type === 'wake_mode') { wake = message; publish(); }
      },
    });
    session.connect();
  }
  if (config.browserEnabled && !control) {
    const url = new URL('/ws/browser', serverURL);
    url.protocol = url.protocol === 'https:' ? 'wss:' : 'ws:';
    url.searchParams.set('device_key',config.deviceKey);
    const socket = createSocket(url.href, { retryDelay, onClose() { controlIdentity = undefined; }, onMessage(request) {
      if (request.type === 'browser_ready') { controlIdentity = request.connection; return; }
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
  if (message.action === 'snapshot') { respond(audioState()); return; }
  if (message.action === 'validate') { respond({ valid: current.browserEnabled && message.connection === controlIdentity }); return; }
  try { configure(message.config); respond({}); } catch (error) { respond({ error: error.message }); }
});
