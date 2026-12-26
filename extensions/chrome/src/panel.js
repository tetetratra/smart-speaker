import themeCSS from '../../../web/src/shared/theme.css';
import { extensionPanelID, extensionPanelProtocol, extensionVoiceLeaseMs, extensionVoiceRefreshMs } from '../../../web/src/features/conversation/extensionAudio.ts';
(() => {
  globalThis.smartSpeakerPanelCleanup?.();
  document.getElementById(extensionPanelID)?.remove();
  const host = document.createElement('div');
  host.id = extensionPanelID;
  // document_startで既存パネルを見つけられるようにする。公開する音声状態は同じサーバーに限る。
  host.dataset.speakerProtocol = extensionPanelProtocol;
  host.dataset.speakerSnapshot = 'pending';
  // ページの大きさやスクロール領域を変更しない。
  host.style.cssText = 'all:initial;position:fixed;right:16px;bottom:16px;z-index:2147483647;max-width:calc(100vw - 32px);pointer-events:none';
  const shadow = host.attachShadow({ mode: 'closed' });
  shadow.innerHTML = `<style>
    ${themeCSS.replaceAll(':root[data-theme="dark"]', ':host([data-theme="dark"])').replaceAll(':root', ':host')}
    section{font:14px/1.5 system-ui;color:#222;width:280px;max-width:calc(100vw - 32px);display:flex;flex-direction:column;align-items:flex-end;gap:8px}
    p{box-sizing:border-box;margin:0;padding:10px 14px;max-width:100%;max-height:25vh;overflow:auto;white-space:pre-wrap;background:#fff;border:1px solid #ddd;border-radius:12px;box-shadow:0 2px 10px #0002;pointer-events:auto}
    p:empty{display:none}button{pointer-events:auto;border:1px solid #bbb;border-radius:50%;width:44px;height:44px;font-size:24px;cursor:pointer;color:var(--live-text)}
    button.off{background:var(--live-status-off)}button.inactive{background:var(--live-status-inactive)}button.normal{background:#fff;color:#252525}button.vad-waiting{background:var(--live-panel-soft)}button.awake{background:var(--live-status-awake)}button.dozing{background:var(--live-status-dozing)}
  </style><section aria-label="スマートスピーカー"><p id="utterance"></p><p id="reply" aria-live="polite"></p><button aria-label="ホワイトボードを開く" title="ホワイトボードを開く" class="off">⌂</button></section>`;
  let rootObserver;
  const mount = () => {
    if (!document.documentElement) return;
    rootObserver?.disconnect();
    document.documentElement.append(host);
  };
  if (document.documentElement) mount();
  else {
    rootObserver = new MutationObserver(mount);
    rootObserver.observe(document, { childList: true });
  }
  let alive = true;
  let heartbeat, refreshing = false, revision = 0;
  const renderVoice = status => {
    host.dataset.speakerSnapshot = 'done';
    if (status === 'ready' || status === 'pending' || status === 'unavailable') {
      host.dataset.speakerVoice = status;
      host.dataset.speakerVoiceUntil = String(Date.now() + extensionVoiceLeaseMs);
      if (heartbeat === undefined) heartbeat = setInterval(refresh, extensionVoiceRefreshMs);
    } else {
      delete host.dataset.speakerVoice;
      delete host.dataset.speakerVoiceUntil;
      clearInterval(heartbeat);
      heartbeat = undefined;
    }
  };
  const render = state => {
    host.dataset.theme = state?.theme === 'dark' ? 'dark' : 'light';
    shadow.querySelector('#utterance').textContent = state?.utterance ?? '';
    shadow.querySelector('#reply').textContent = state?.text ?? '';
    shadow.querySelector('button').className = state?.mode ?? 'off';
    // tabs.queryと通知の間にタブが移動しても、別オリジンのDOMには状態を書かない。
    renderVoice(state?.voiceOrigin === location.origin ? state.voiceStatus : undefined);
  };
  shadow.querySelector('button').onclick = () => void chrome.runtime.sendMessage({ target: 'speaker-worker', action: 'home' });
  const onMessage = message => {
    if (message?.target !== 'speaker-panel') return;
    revision++;
    render(message.state);
  };
  async function refresh() {
    if (!alive || refreshing) return;
    refreshing = true;
    const requested = revision;
    try {
      const response = await chrome.runtime.sendMessage({ target: 'speaker-worker', action: 'snapshot' });
      if (alive && requested === revision) render(response?.result);
    } catch {
      // 一時的なWorker停止では直前の有効期限を延ばさない。初回だけは確認完了を知らせる。
      if (alive && requested === revision && !host.dataset.speakerVoice) renderVoice(undefined);
    } finally {
      refreshing = false;
    }
  }
  const onVisible = () => { if (document.visibilityState === 'visible') void refresh(); };
  chrome.runtime.onMessage.addListener(onMessage);
  document.addEventListener('visibilitychange', onVisible);
  globalThis.smartSpeakerPanelCleanup = () => {
    alive = false;
    rootObserver?.disconnect();
    clearInterval(heartbeat);
    document.removeEventListener('visibilitychange', onVisible);
    try { chrome.runtime.onMessage.removeListener(onMessage); } catch {}
    host.remove();
  };
  void refresh();
})();
