import { executeBrowserOperation } from './src/browser.js';
const offscreenURL = chrome.runtime.getURL('offscreen.html');
let creating;
let configuration = Promise.resolve();
let operations = Promise.resolve();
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
  const config = await chrome.storage.local.get({ serverURL: '', voiceEnabled: true, browserEnabled: false });
  if (!config.serverURL) return;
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
function scheduleConfigure() {
  configuration = configuration.catch(() => {}).then(configure);
  return configuration;
}
async function broadcast(state) {
  await chrome.storage.session.set({ speakerState: state });
  const tabs = await chrome.tabs.query({});
  await Promise.all(tabs.map(tab => chrome.tabs.sendMessage(tab.id, { target: 'speaker-panel', state }).catch(() => {})));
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
    return (await chrome.storage.session.get('speakerState')).speakerState ?? {};
  }
  if (message.action === 'home' && sender.tab?.id) {
    const { serverURL } = await chrome.storage.local.get('serverURL');
    if (serverURL) await chrome.tabs.update(sender.tab.id, { url: new URL('/whiteboard', serverURL).href });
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
chrome.runtime.onInstalled.addListener(details => { if (details.reason === 'install') void chrome.runtime.openOptionsPage(); void scheduleConfigure().catch(console.error); });
chrome.runtime.onStartup.addListener(() => { void scheduleConfigure(); });
// Offscreen自体が失われた場合も、閲覧ページの操作を待たずに復旧する。
chrome.alarms.onAlarm.addListener(() => { void scheduleConfigure().catch(console.error); });
void chrome.alarms.create('speaker-recover', { periodInMinutes: 1 });
void scheduleConfigure().catch(console.error);
