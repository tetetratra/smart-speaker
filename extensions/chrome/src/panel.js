import themeCSS from '../../../web/src/shared/theme.css';
(() => {
  // 同じタブへの再注入では古いリスナーとDOMを取り除く。拡張の再読み込みで残ったDOMも交換する。
  globalThis.smartSpeakerPanelCleanup?.();
  document.getElementById('smart-speaker-extension')?.remove();
  const host = document.createElement('div');
  host.id = 'smart-speaker-extension';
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
  document.documentElement.append(host);
  const render = state => {
    host.dataset.theme = state?.theme === 'dark' ? 'dark' : 'light';
    shadow.querySelector('#utterance').textContent = state?.utterance ?? '';
    shadow.querySelector('#reply').textContent = state?.text ?? '';
    shadow.querySelector('button').className = state?.mode ?? 'off';
  };
  shadow.querySelector('button').onclick = () => void chrome.runtime.sendMessage({ target: 'speaker-worker', action: 'home' });
  const onMessage = message => { if (message?.target === 'speaker-panel') render(message.state); };
  chrome.runtime.onMessage.addListener(onMessage);
  globalThis.smartSpeakerPanelCleanup = () => {
    if (chrome.runtime.id) chrome.runtime.onMessage.removeListener(onMessage);
    host.remove();
  };
  void chrome.runtime.sendMessage({ target: 'speaker-worker', action: 'snapshot' }).then(response => render(response?.result)).catch(() => {});
})();
