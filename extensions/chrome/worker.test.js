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
   onMessage:{addListener:fn=>events.message=fn},onInstalled:{addListener:fn=>events.installed=fn},onStartup:{addListener:fn=>events.startup=fn},
   sendMessage:async message=>message.action==='validate'?{valid:true}:{},openOptionsPage:async()=>{},
  },
  offscreen:{createDocument:async()=>{documents++;hasDocument=true;},closeDocument:async()=>{hasDocument=false;}},
  alarms:{onAlarm:{addListener:fn=>events.alarm=fn},create:async()=>{}},action:{onClicked:{addListener(){}}},tabs:{query:async()=>[],update:async(id,options)=>calls.push({id,url:options.url})},
 };
 function boot(){runInNewContext(source,{chrome,console,URL,fetch:async()=>({ok:true,json:async()=>({version:'a'.repeat(64)})}),executeBrowserOperation:async(req,authorize)=>{await authorize();calls.push(req.name);return {ok:true};}});}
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

test('ビルドの変更だけで再読み込みし、既存タブに表示を再注入する', async()=>{
 const source=(await readFile(new URL('./worker.js',import.meta.url),'utf8')).replace(/^import .*\n/,'');
 const session={};let version='a'.repeat(64),reloads=0,reads=0;const events={},injected=[];let query;
 const chrome={
  storage:{local:{async get(){return {serverURL:''};}},session:{async get(key){return {[key]:session[key]};},async set(values){Object.assign(session,values);}}},
  runtime:{id:'id',getURL:path=>'chrome-extension://id/'+path,reload(){reloads++;},
   onMessage:{addListener:fn=>events.message=fn},onInstalled:{addListener:fn=>events.installed=fn},onStartup:{addListener:fn=>events.startup=fn},openOptionsPage:async()=>{}},
  alarms:{onAlarm:{addListener:fn=>events.alarm=fn},create:async()=>{}},action:{onClicked:{addListener(){}}},
  tabs:{query:async args=>{query=args;return [{id:1},{id:2},{id:3}];}},scripting:{executeScript:async args=>{injected.push(args.target.tabId);if(args.target.tabId===2)throw new Error('closed');}},
 };
 const boot=()=>runInNewContext(source,{chrome,console,URL,fetch:async()=>{reads++;return {ok:true,json:async()=>({version})};},executeBrowserOperation:async()=>{}});
 const flush=()=>new Promise(resolve=>setImmediate(resolve));
 const tick=()=>events.alarm({name:'speaker-recover'});
 boot();await flush();assert.equal(session.speakerBuildVersion,version);assert.equal(reloads,0);
 boot();await flush();assert.equal(reloads,0,'Workerを再生成しても同一ビルドは再読み込みしない');
 const oldReads=reads;events.alarm({name:'other'});await flush();assert.equal(reads,oldReads);tick();await flush();assert.equal(reloads,0);
 version='incomplete';tick();await flush();assert.equal(reloads,0);assert.equal(session.speakerBuildVersion,'a'.repeat(64));
 version='b'.repeat(64);tick();tick();await flush();assert.equal(reloads,1);assert.equal(session.speakerBuildVersion,'a'.repeat(64));
 // Chromeの拡張再読み込みでsessionはクリアされ、onInstalled(update)が起きる。
 delete session.speakerBuildVersion;boot();events.installed({reason:'update'});await flush();
 assert.equal(session.speakerBuildVersion,version);assert.equal(reloads,1);assert.deepEqual(Array.from(query.url),['http://*/*','https://*/*']);assert.deepEqual(injected,[1,2,3]);
});
