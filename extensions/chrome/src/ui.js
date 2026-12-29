import { homeIcon, settingsIcon, browserIcon } from '../../../web/src/features/conversation/speakerPanel.ts';
import {screenFromLocation,screenURL} from '../../../web/src/app/routePaths.ts';
import controlCSS from '../../../web/src/features/conversation/speakerControl.css';
const params = new URLSearchParams(location.hash.slice(1));
const token = params.get('token');
const inner = document.querySelector('#screen');
const options = document.querySelector('#options');
const controls = document.querySelector('#controls');
const message = document.querySelector('#message');
let serverURL, deviceKey, speakerState;
const request = action => chrome.runtime.sendMessage({ target:'speaker-worker', action, token });
const notify = type => window.parent.postMessage({type}, '*');
// URLは拡張内のフレームだけに適用する。任意の外部URLは開かない。
function screenPath(path) {
  const url = new URL(path || '/app', serverURL);
  return url.origin === serverURL ? screenURL(screenFromLocation(url.pathname), url.search) : '/app';
}
function showScreen(path) {
  if (!serverURL) return showOptions();
  options.hidden = controls.hidden = true;
  inner.src = new URL(screenPath(path), serverURL).href;
  inner.hidden = false;
  message.hidden = true;
}
function showOptions() {
  inner.hidden = true;
  // 共通画面の設定から、拡張機能の接続先や権限を設定できる。
  options.src = chrome.runtime.getURL('options.html');
  options.hidden = controls.hidden = false;
  message.hidden = true;
  notify('speaker:overlay-ready');
}
function button(label, icon, click) {
  const element = document.createElement('button');
  element.type = 'button'; element.className = 'speaker-round-control';
  element.setAttribute('aria-label',label); element.title = label;
  element.innerHTML = '<svg viewBox="0 0 24 24" aria-hidden="true">' + icon + '</svg>';
  element.onclick = click;
  return element;
}
const style = document.createElement('style'); style.textContent = controlCSS; document.head.append(style);
const right = document.createElement('div');
right.append(button('ブラウザ',browserIcon,()=>notify('speaker:overlay-close')),button('ホーム',homeIcon,()=>{void request('home');showScreen('/app');}));
controls.append(button('設定',settingsIcon,showOptions),right);
window.addEventListener('message',event=>{
  if (!serverURL || event.origin !== serverURL || event.source !== inner.contentWindow) return;
  if (event.data?.type === 'speaker:frame-ready') {
    sendFrameConfig();
    return;
  }
  if (event.data?.type !== 'speaker:frame-action') return;
  switch (event.data.action) {
    case 'ready': notify('speaker:overlay-ready'); break;
    case 'home': void request('home'); break;
    case 'browser': notify('speaker:overlay-close'); break;
    case 'options': showOptions(); break;
  }
});
function sendFrameConfig() {
  if (!serverURL || !deviceKey) return;
  const {mode, mic, recognition, cameraStatus} = speakerState?.serverURL === serverURL ? speakerState : {};
  inner.contentWindow?.postMessage({type:'speaker:frame-config',deviceKey,mode,mic,recognition,cameraStatus},serverURL);
}
async function initialize() {
  const response = await request('get_ui');
  if (!response?.result) throw new Error('このフレームを開く権限がありません。');
  ({serverURL,deviceKey} = response.result);
  speakerState = (await chrome.storage.session.get('speakerState')).speakerState;
  if (serverURL) serverURL = new URL(serverURL).origin;
  if (serverURL && deviceKey) showScreen(params.get('path'));
  else showOptions();
}
void initialize().catch(error => {message.textContent=error.message;});
chrome.storage.onChanged.addListener((changes,area)=>{
  if (area === 'local' && changes.serverURL) void initialize();
  if (area === 'session' && changes.speakerState && deviceKey) { speakerState = changes.speakerState.newValue; sendFrameConfig(); }
});
