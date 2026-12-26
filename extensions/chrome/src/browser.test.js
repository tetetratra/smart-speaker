import { test, afterEach } from 'node:test';
import assert from 'node:assert/strict';
import { executeBrowserOperation, pageOperation } from './browser.js';
const original = globalThis.chrome;
afterEach(() => { globalThis.chrome = original; });
function chromeWith(tab = { id: 7, url: 'https://example.com', windowId: 1 }) {
  const calls = [];
  globalThis.chrome = {
    tabs: { query: async () => [tab], update: async (id,args) => calls.push(['update',id,args]), goBack: async id => calls.push(['back',id]) },
    scripting: { executeScript: async args => { calls.push(['script',args]); return [{result:{title:'page',elements:[]}}]; } },
  };
  return calls;
}
const request = (name,args={}) => ({name, args, deadline:Date.now()+10000, connection:'test-connection'});
test('期限切れはChrome APIを呼ぶ前に拒否する', async () => {
 const calls=chromeWith();await assert.rejects(executeBrowserOperation({...request('browser_click'),deadline:0}),/期限/);assert.deepEqual(calls,[]);
});
test('ページ遷移は同じタブを使い、危険なURLを拒否する',async()=>{
 const calls=chromeWith();await executeBrowserOperation(request('browser_navigate',{url:'https://example.org/next'}));
 assert.deepEqual(calls,[['update',7,{url:'https://example.org/next'}]]);
 await assert.rejects(executeBrowserOperation(request('browser_navigate',{url:'javascript:alert(1)'})),/HTTP/);
});
test('内部ページは操作できないことを明示する',async()=>{
 chromeWith({id:7,url:'chrome://extensions',windowId:1});await assert.rejects(executeBrowserOperation(request('browser_snapshot')),/HTTP/);
});
test('要素操作に接続と期限を渡す',async()=>{
 const calls=chromeWith();const req=request('browser_type',{target:'ref',text:'hello'});await executeBrowserOperation(req);
 assert.equal(calls[0][1].target.tabId,7);assert.deepEqual(calls[0][1].args,['type',req.args,req.connection,req.deadline]);
});
test('ページ側の未対応・古い参照エラーを成功に変えない',async()=>{
 chromeWith();chrome.scripting.executeScript=async()=>[{result:{error:'参照が古い'}}];
 await assert.rejects(executeBrowserOperation(request('browser_click',{target:'old'})),/参照が古い/);
});
test('撮影中にタブが変わった場合は画像を返さない',async()=>{
 chromeWith();let queries=0;
 chrome.tabs.query=async()=>[{id:++queries===1?7:8,url:'https://example.com',windowId:1}];
 chrome.tabs.captureVisibleTab=async()=> 'data:image/jpeg;base64,test';
 chrome.scripting.executeScript=async()=>[{result:{document:'same'}}];
 await assert.rejects(executeBrowserOperation(request('browser_take_screenshot')),/表示先が変わり/);
});

test('タブ照会後に期限が過ぎたページ遷移を実行しない',async()=>{
 const calls=chromeWith();const req=request('browser_navigate',{url:'https://example.org'});
 chrome.tabs.query=async()=>{req.deadline=0;return [{id:7,url:'https://example.com',windowId:1}];};
 await assert.rejects(executeBrowserOperation(req),/期限/);assert.deepEqual(calls,[]);
});
test('処理途中で操作許可がなくなった場合も実行直前に拒否する',async()=>{
 const calls=chromeWith();let checks=0;
 await assert.rejects(executeBrowserOperation(request('browser_navigate',{url:'https://example.org'}),async()=>{if(++checks>1)throw new Error('OFF');}),/OFF/);
 assert.deepEqual(calls,[]);
});


test('数値valueを持つリスト項目があってもsnapshotを取得できる', () => {
 const names=['document','location','getComputedStyle','__smartSpeakerBrowser'];
 const saved=names.map(name=>[name,Object.getOwnPropertyDescriptor(globalThis,name)]);
 const element={id:'',tagName:'LI',value:2,innerText:'リスト項目',shadowRoot:null,
   matches:()=>true,getClientRects:()=>[{}],getAttribute:name=>name==='role'?'listitem':null};
 try {
  globalThis.document={querySelectorAll:selector=>selector==='iframe'?[]:[element],body:{innerText:'リスト項目'},title:'検証ページ'};
  globalThis.location={href:'https://example.com'};
  globalThis.getComputedStyle=()=>({visibility:'visible'});
  const result=pageOperation('snapshot',{},'connection',Date.now()+1000);
  assert.equal(result.error,undefined);
  assert.equal(result.elements[0].name,'リスト項目');
  assert.equal(result.elements[0].value,undefined);
 } finally {for(const [name,descriptor]of saved){if(descriptor)Object.defineProperty(globalThis,name,descriptor);else delete globalThis[name];}}
});
