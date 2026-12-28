import themeCSS from '../../../web/src/shared/theme.css';
import speakerControlCSS from '../../../web/src/features/conversation/speakerControl.css';
import historyToneCSS from '../../../web/src/features/whiteboard/historyTone.css';
import { createSpeakerPanel } from '../../../web/src/features/conversation/speakerPanel.ts';
import { extensionPanelID, extensionPanelProtocol, extensionVoiceLeaseMs, extensionVoiceRefreshMs } from '../../../web/src/features/conversation/extensionAudio.ts';
(() => {
  globalThis.smartSpeakerPanelCleanup?.();
  document.getElementById(extensionPanelID)?.remove();
  const panel = createSpeakerPanel(themeCSS + speakerControlCSS, historyToneCSS, () => void chrome.runtime.sendMessage({ target: 'speaker-worker', action: 'home' }));
  const { host } = panel;
  host.id = extensionPanelID;
  // document_startで既存パネルを見つけられるようにする。公開する音声状態は同じサーバーに限る。
  host.dataset.speakerProtocol = extensionPanelProtocol;
  host.dataset.speakerSnapshot = 'pending';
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
    panel.render(state);
    renderVoice(state?.voiceStatus);
    if (state?.voiceOrigin === location.origin && state.deviceKey) host.dataset.speakerDeviceKey = state.deviceKey;
    else delete host.dataset.speakerDeviceKey;
  };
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
    panel.dispose();
  };
  void refresh();
})();
