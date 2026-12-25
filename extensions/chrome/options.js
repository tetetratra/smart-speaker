const server = document.querySelector('#server');
const voice = document.querySelector('#voice');
const browser = document.querySelector('#browser');
const result = document.querySelector('#result');
const config = await chrome.storage.local.get({ serverURL: '', voiceEnabled: true, browserEnabled: false });
server.value = config.serverURL;
voice.checked = config.voiceEnabled;
browser.checked = config.browserEnabled;
async function permit() {
  const stream = await navigator.mediaDevices.getUserMedia({ audio: true });
  stream.getTracks().forEach(track => track.stop());
}
document.querySelector('#permission').onclick = async () => {
  try { await permit(); result.textContent = 'マイクを許可しました。'; }
  catch (error) { result.textContent = error.message; }
};
document.querySelector('#settings').onsubmit = async event => {
  event.preventDefault();
  try {
    const url = new URL(server.value);
    if (!['http:', 'https:'].includes(url.protocol) || url.username || url.password || url.search || url.hash || !['', '/'].includes(url.pathname)) throw new Error('アプリのURLをパスや認証情報なしで入力してください。');
    if (voice.checked) await permit();
    const response = await chrome.runtime.sendMessage({ target: 'speaker-worker', action: 'configure', config: {
      serverURL: url.origin, voiceEnabled: voice.checked, browserEnabled: browser.checked,
    } });
    if (response.error) throw new Error(response.error);
    result.textContent = '保存しました。';
  } catch (error) { result.textContent = error.message; }
};
