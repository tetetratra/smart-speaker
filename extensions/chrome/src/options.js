import { acquireCameraStream } from '../../../web/src/features/screencapture/cameraStream.ts';
import { cameraPermission } from '../../../web/src/features/screencapture/cameraIntent.ts';
const server = document.querySelector('#server');
const voice = document.querySelector('#voice');
const browser = document.querySelector('#browser');
const camera = document.querySelector('#camera');
const result = document.querySelector('#result');
const config = await chrome.storage.local.get({ serverURL: '', voiceEnabled: true, browserEnabled: false, cameraEnabled: false });
server.value = config.serverURL;
voice.checked = config.voiceEnabled;
browser.checked = config.browserEnabled;
camera.checked = config.cameraEnabled;
async function permit() {
  const stream = await navigator.mediaDevices.getUserMedia({ audio: true });
  stream.getTracks().forEach(track => track.stop());
}
document.querySelector('#permission').onclick = async () => {
  try { await permit(); result.textContent = 'マイクを許可しました。'; }
  catch (error) { result.textContent = error.message; }
};
let saving = false;
document.querySelector('#settings').onsubmit = async event => {
  event.preventDefault();
  if (saving) return;
  saving = true;
  try {
    const url = new URL(server.value);
    if (!['http:', 'https:'].includes(url.protocol) || url.username || url.password || url.search || url.hash || !['', '/'].includes(url.pathname)) throw new Error('アプリのURLをパスや認証情報なしで入力してください。');
    const next = { serverURL: url.origin, voiceEnabled: voice.checked, browserEnabled: browser.checked, cameraEnabled: camera.checked };
    if (next.voiceEnabled && (!config.voiceEnabled || !config.serverURL)) await permit();
    if (next.cameraEnabled && (await cameraPermission())?.state !== 'granted') {
      // 初回の許可取得も映像入力を開くため、既存のページが取得中なら競合する。
      // 設定保存前なので勝手に止めず、本人が解放できるエラーを返す。
      const release = await chrome.runtime.sendMessage({ target: 'speaker-worker', action: 'configure', config: next, checkCameraRelease: true });
      if (release?.result?.cameraReleased !== true) throw new Error('Web側のカメラ共有をOFFにしてから、もう一度保存してください。');
      const stream = await acquireCameraStream();
      stream.getTracks().forEach(track => track.stop());
    }
    const response = await chrome.runtime.sendMessage({ target: 'speaker-worker', action: 'configure', config: next });
    if (response.error) throw new Error(response.error);
    Object.assign(config, next);
    result.textContent = '保存しました。';
  } catch (error) { result.textContent = error.message; }
  finally { saving = false; }
};
