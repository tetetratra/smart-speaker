import {test} from 'node:test';
import assert from 'node:assert/strict';
import {readFile} from 'node:fs/promises';
import {runInNewContext} from 'node:vm';

test('Worker再生成後は既存Offscreenを使い、OFFと接続先変更後の要求を拒否する',async()=>{
 const source=(await readFile(new URL('./worker.js',import.meta.url),'utf8')).replace(/^import .*\n/,'');
 const values={serverURL:'https://server-a.test',voiceEnabled:true,browserEnabled:true};
 const events={};const calls=[];let documents=0;let hasDocument=true;
 const local={
  async get(keys){if(Array.isArray(keys)) return Object.fromEntries(keys.map(key=>[key,values[key]]));if(typeof keys==='string')return {[keys]:values[keys]};return {...keys,...values};},
  async set(next){Object.assign(values,next);},
 };
 const chrome={
  storage:{local,session:{async set(){},async get(){return {};},async remove(){}}},
  runtime:{id:'id',getURL:path=>'chrome-extension://id/'+path,
   getContexts:async()=>hasDocument?[{}]:[],
   onUpdateAvailable:{addListener:fn=>events.update=fn},onMessage:{addListener:fn=>events.message=fn},onInstalled:{addListener:fn=>events.installed=fn},onStartup:{addListener:fn=>events.startup=fn},
   sendMessage:async message=>message.action==='validate'?{valid:true}:{},openOptionsPage:async()=>{},
  },
  offscreen:{createDocument:async()=>{documents++;hasDocument=true;},closeDocument:async()=>{hasDocument=false;}},
  alarms:{onAlarm:{addListener:fn=>events.alarm=fn},create:async()=>{}},action:{onClicked:{addListener(){}}},tabs:{query:async()=>[],update:async(id,options)=>calls.push({id,url:options.url})},
 };
 function boot(){runInNewContext(source,{chrome,console,URL,executeBrowserOperation:async(req,authorize)=>{await authorize();calls.push(req.name);return {ok:true};}});}
 const flush=()=>new Promise(resolve=>setImmediate(resolve));
 const message=(data,url='offscreen.html')=>new Promise(resolve=>events.message({target:'speaker-worker',...data},{id:'id',url:chrome.runtime.getURL(url)},resolve));
 boot();await flush();boot();await flush();assert.equal(documents,0,'Worker復帰でOffscreenを作り直さない');
 const request={name:'browser_snapshot',connection:'a',serverURL:'https://server-a.test'};
 assert.ok((await message({action:'browser',request})).result);
 values.browserEnabled=false;assert.match((await message({action:'browser',request})).error,/OFF/);
 values.browserEnabled=true;values.serverURL='https://server-b.test';assert.match((await message({action:'browser',request})).error,/変更/);
 assert.equal(calls.length,1);
 // 通常ページから設定変更やブラウザ操作要求を偽装できない。
 assert.match((await message({action:'configure',config:{}},'https://example.com')).error,/許可/);
 // ホームボタンは押されたタブをホワイトボード専用画面へ移動する。
 const home=(sender)=>new Promise(resolve=>events.message({target:'speaker-worker',action:'home'},{id:'id',...sender},resolve));
 values.serverURL='http://server-b.test:8081';
 assert.ok((await home({tab:{id:42}})).result);
 assert.deepEqual(calls.at(-1),{id:42,url:'http://server-b.test:8081/whiteboard'});
 values.serverURL='https://server-b.test/';
 assert.ok((await home({tab:{id:17}})).result);
 assert.deepEqual(calls.at(-1),{id:17,url:'https://server-b.test/whiteboard'});
 const count=calls.length;
 values.serverURL='';
 assert.ok((await home({tab:{id:17}})).result);
 assert.equal(calls.length,count);
 values.serverURL='https://server-b.test';
 values.voiceEnabled=false;values.browserEnabled=false;
 await message({action:'configure',config:values},'options.html');assert.equal(hasDocument,false);
});

test('自己ホストの新版がある場合だけChrome標準の更新確認を要求する',async()=>{
 const source=(await readFile(new URL('./worker.js',import.meta.url),'utf8')).replace(/^import .*\n/,'');
 const events={},session={},injected=[];let version='1.2.3',id='id',checks=0,reloads=0,reads=0;
 const chrome={
  storage:{local:{async get(){return {serverURL:''};}},session:{async get(key){return {[key]:session[key]};},async set(values){Object.assign(session,values);}}},
  runtime:{id:'id',getURL:path=>'chrome-extension://id/'+path,getManifest:()=>({version:'1.2.3',update_url:'https://test/chrome-extension/updates.xml'}),reload(){reloads++;},requestUpdateCheck:async()=>{checks++;return {status:'throttled'};},
   onMessage:{addListener:fn=>events.message=fn},onUpdateAvailable:{addListener:fn=>events.update=fn},onInstalled:{addListener:fn=>events.installed=fn},onStartup:{addListener:fn=>events.startup=fn},openOptionsPage:async()=>{}},
  alarms:{onAlarm:{addListener:fn=>events.alarm=fn},create:async()=>{}},action:{onClicked:{addListener(){}}},
  tabs:{query:async()=>[{id:1},{id:2}]},scripting:{executeScript:async args=>{injected.push(args.target.tabId);if(args.target.tabId===1)throw new Error('closed');}},
 };
 runInNewContext(source,{chrome,console,URL,fetch:async(url)=>{assert.equal(url.href,'https://test/chrome-extension/version.json');reads++;return {ok:true,json:async()=>({id,version})};},executeBrowserOperation:async()=>{}});
 const flush=()=>new Promise(resolve=>setImmediate(resolve));const tick=()=>events.alarm({name:'speaker-recover'});
 await flush();tick();await flush();assert.equal(checks,0);assert.equal(reads,1);
 version='1.2.2';tick();await flush();assert.equal(checks,0);
 version='1.2.4';id='wrong';tick();await flush();assert.equal(checks,0);
 id='id';tick();await flush();assert.equal(checks,1);tick();await flush();assert.equal(checks,1);
 version='1.2.5';tick();await flush();assert.equal(checks,2);
 events.update({version});events.update({version});assert.equal(reloads,1);
 events.installed({reason:'update'});await flush();assert.deepEqual(injected,[1,2]);
});
