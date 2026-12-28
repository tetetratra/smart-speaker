import { executeBrowserOperation } from './src/browser.js';
import { sameOrigin, voiceAnnouncement, panelState } from './src/voiceStatus.js';
const offscreenURL = chrome.runtime.getURL('offscreen.html');
let creating;
let configuration = Promise.resolve();
let operations = Promise.resolve();
let reloading = false;
async function exists() {
  return (await chrome.runtime.getContexts({ contextTypes: ['OFFSCREEN_DOCUMENT'], documentUrls: [offscreenURL] })).length > 0;
}
async function ensureOffscreen() {
  if (creating) return creating;
  creating = (async () => {
    if (!await exists()) await chrome.offscreen.createDocument({ url: 'offscreen.html', reasons: ['WEB_RTC', 'USER_MEDIA'],
      justification: '閲覧タブやService Workerの寿命から独立して音声会話とブラウザ操作接続を維持するため' });
  })();
  try { await creating; } finally { creating = undefined; }
}
async function configure() {
  const config = await chrome.storage.local.get({ serverURL: '', voiceEnabled: true, browserEnabled: false, deviceKey: '' });
  if (!config.serverURL) return;
  if (!config.deviceKey) { config.deviceKey = crypto.randomUUID(); await chrome.storage.local.set({ deviceKey: config.deviceKey }); }
  if (!config.voiceEnabled && !config.browserEnabled) {
    if (await exists()) {
      await chrome.runtime.sendMessage({ target: 'speaker-offscreen', config });
      await chrome.offscreen.closeDocument();
    }
    await chrome.storage.session.remove('speakerState');
    return;
  }
  await ensureOffscreen();
  const response = await chrome.runtime.sendMessage({ target: 'speaker-offscreen', config });
  if (response?.error) throw new Error(response.error);
}
function reloadForUpdate() {
  if (reloading) return;
  reloading = true;
  chrome.runtime.reload();
}
async function injectPanels() {
  const tabs = await chrome.tabs.query({ url: ['http://*/*', 'https://*/*'] });
  // 既存タブのページや入力を再読み込みせず、同梱の表示だけを更新する。
  await Promise.allSettled(tabs.map(tab => chrome.scripting.executeScript({ target: { tabId: tab.id }, files: ['panel.js'] })));
}
// Chrome自体も自動更新を確認するが、公開版が変わったときだけ既存の復旧チェックから確認を促す。
async function checkForUpdate() {
  const manifest = chrome.runtime.getManifest();
  if (!manifest.update_url || reloading) return;
  const numeric = version => typeof version === 'string' && /^1\.\d{1,5}\.\d{1,5}$/.test(version)
    ? Number(version.split('.')[1]) * 65536 + Number(version.split('.')[2]) : 0;
  try {
    const response = await fetch(new URL('version.json', manifest.update_url), { cache: 'no-store' });
    if (!response.ok) return;
    const {id, version} = await response.json();
    if (id !== chrome.runtime.id || numeric(version) <= numeric(manifest.version)) return;
    const { speakerUpdateCheck } = await chrome.storage.session.get('speakerUpdateCheck');
    if (speakerUpdateCheck?.version === version && Date.now() - speakerUpdateCheck.at < 15 * 60_000) return;
    await chrome.storage.session.set({speakerUpdateCheck:{version,at:Date.now()}});
    const result = await chrome.runtime.requestUpdateCheck();
    if (result?.status === 'update_available') reloadForUpdate();
  } catch (error) { console.warn('拡張の更新確認に失敗しました', error); }
}
function scheduleConfigure() {
  configuration = configuration.catch(() => {}).then(configure);
  return configuration;
}
async function broadcast(state) {
  await chrome.storage.session.set({ speakerState: state });
  const config = await chrome.storage.local.get({serverURL: '', voiceEnabled: true, deviceKey: ''});
  const tabs = await chrome.tabs.query({});
  await Promise.all(tabs.map(tab => chrome.tabs.sendMessage(tab.id, { target: 'speaker-panel', state: panelState(state, voiceAnnouncement(config, state, tab.url), config.serverURL, config.deviceKey) }).catch(() => {})));
}
async function handle(message, sender) {
  if (message.action === 'configure' && sender.url === chrome.runtime.getURL('options.html')) {
    await chrome.storage.local.set(message.config);
    await scheduleConfigure();
    return {};
  }
  if (message.action === 'state' && sender.url === offscreenURL) return broadcast(message.state);
  if (message.action === 'browser' && sender.url === offscreenURL) {
    // Worker再生成後もOFFを必ずローカル設定から確認し、操作は一つずつ行う。
    const operation = operations.catch(() => {}).then(async () => {
      const authorize = async () => {
        const config = await chrome.storage.local.get(['browserEnabled','serverURL']);
        if (!config.browserEnabled) throw new Error('このChromeのブラウザ操作はOFFです');
        if (config.serverURL !== message.request.serverURL) throw new Error('操作元のサーバーはすでに変更されました');
        const { valid } = await chrome.runtime.sendMessage({ target: 'speaker-offscreen', action:'validate', connection:message.request.connection });
        if (!valid) throw new Error('操作元の接続はすでに終了しました');
      };
      return executeBrowserOperation(message.request, authorize);
    });
    operations = operation;
    return operation;
  }
  if (message.action === 'snapshot') {
    const state = (await chrome.storage.session.get('speakerState')).speakerState;
    const config = await chrome.storage.local.get({serverURL: '', voiceEnabled: true, deviceKey: ''});
    let live;
    // 保存済みの状態だけでは、Offscreen消失や設定変更を見落とす。該当タブからの要求時だけ実体を確かめる。
    if (config.voiceEnabled && sameOrigin(config.serverURL, sender.url)) {
      await configuration.catch(() => {});
      if (await exists()) live = await chrome.runtime.sendMessage({ target: 'speaker-offscreen', action: 'snapshot' }).catch(() => undefined);
    }
    const latest = await chrome.storage.local.get({serverURL: '', voiceEnabled: true, deviceKey: ''});
    return panelState(state, voiceAnnouncement(latest, live, sender.url), latest.serverURL, latest.deviceKey);
  }
  if (message.action === 'home' && sender.tab?.id) {
    const { serverURL } = await chrome.storage.local.get('serverURL');
    if (serverURL) await chrome.tabs.update(sender.tab.id, { url: new URL('/app', serverURL).href });
    return {};
  }
  throw new Error('許可されていない操作です');
}
chrome.runtime.onMessage.addListener((message, sender, respond) => {
  if (message?.target !== 'speaker-worker' || sender.id !== chrome.runtime.id) return;
  handle(message, sender).then(result => respond({ result }), error => respond({ error: error.message }));
  return true;
});
chrome.action.onClicked.addListener(() => chrome.runtime.openOptionsPage());
chrome.runtime.onInstalled.addListener(details => {
  if (details.reason === 'install') void chrome.runtime.openOptionsPage();
  void injectPanels().catch(console.error);
  void scheduleConfigure().catch(console.error);
});
chrome.runtime.onUpdateAvailable.addListener(reloadForUpdate);
chrome.runtime.onStartup.addListener(() => { void scheduleConfigure(); });
// Offscreen自体が失われた場合も、閲覧ページの操作を待たずに復旧する。
chrome.alarms.onAlarm.addListener(alarm => {
  if (alarm.name !== 'speaker-recover') return;
  void scheduleConfigure().catch(console.error);
  void checkForUpdate();
});
void chrome.alarms.create('speaker-recover', { periodInMinutes: 1 });
void scheduleConfigure().catch(console.error);
