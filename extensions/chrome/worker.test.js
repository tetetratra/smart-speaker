import {test} from 'node:test';
import assert from 'node:assert/strict';
import {readFile} from 'node:fs/promises';
import {runInNewContext} from 'node:vm';
import {sameOrigin,voiceAnnouncement,panelState} from './src/voiceStatus.js';

test('Worker再生成後は既存Offscreenを使い、OFFと接続先変更後の要求を拒否する',async()=>{
 const source=(await readFile(new URL('./worker.js',import.meta.url),'utf8')).replace(/^import .*\n/gm,'');
 const values={serverURL:'https://server-a.test',voiceEnabled:true,browserEnabled:true,deviceKey:'test-key'};
 const events={};const calls=[];const stored={};let documents=0;let hasDocument=true;
 const local={
  async get(keys){if(Array.isArray(keys)) return Object.fromEntries(keys.map(key=>[key,values[key]]));if(typeof keys==='string')return {[keys]:values[keys]};return {...keys,...values};},
  async set(next){Object.assign(values,next);},
 };
 const chrome={
  storage:{local,session:{async set(v){Object.assign(stored,v)},async get(k){return {[k]:stored[k]}},async remove(k){delete stored[k]}}},
  runtime:{id:'id',getURL:path=>'chrome-extension://id/'+path,
   getContexts:async()=>hasDocument?[{}]:[],
   onUpdateAvailable:{addListener:fn=>events.update=fn},onMessage:{addListener:fn=>events.message=fn},onInstalled:{addListener:fn=>events.installed=fn},onStartup:{addListener:fn=>events.startup=fn},
   sendMessage:async message=>{if(message.action==='home')calls.push('home');return message.action==='validate'?{valid:true}:{} },openOptionsPage:async()=>{},
  },
  offscreen:{createDocument:async()=>{documents++;hasDocument=true;},closeDocument:async()=>{hasDocument=false;}},
  alarms:{onAlarm:{addListener:fn=>events.alarm=fn},create:async()=>{}},action:{onClicked:{addListener(){}}},tabs:{query:async()=>[],update:async(id,options)=>calls.push({id,url:options.url})},
 };
 function boot(){runInNewContext(source,{chrome,console,URL,crypto,sameOrigin,voiceAnnouncement,panelState,executeBrowserOperation:async(req,authorize)=>{await authorize();calls.push(req.name);return {ok:true};}});}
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
 // ホームはOffscreenに処理を頼むだけで、閲覧中のURLを変えない。
 const from=(data,sender)=>new Promise(resolve=>events.message({target:'speaker-worker',...data},{id:'id',...sender},resolve));
 values.serverURL='http://server-b.test:8081';
 const tab={tab:{id:42},frameId:0,url:'https://example.com/'};
 assert.ok((await from({action:'home'},tab)).result);
 assert.equal(calls.at(-1),'home');
 assert.equal(calls.some(call=>typeof call==='object'),false);
 const token=(await from({action:'create_ui'},tab)).result.token;
 assert.ok(token);
 const iframe={tab:{id:42},frameId:1,url:chrome.runtime.getURL('ui.html')+'#token='+token};
 assert.equal((await from({action:'get_ui',token},iframe)).result.serverURL,values.serverURL);
 assert.match((await from({action:'get_ui',token:'wrong'},iframe)).error,/許可/);
 assert.match((await from({action:'get_ui',token},{...iframe,tab:{id:17}})).error,/許可/);
 assert.match((await from({action:'get_ui',token},{...iframe,url:'https://example.com/'})).error,/許可/);
 assert.ok((await from({action:'home',token},iframe)).result);
 const count=calls.length;
 values.serverURL='';
 assert.ok((await from({action:'home'},tab)).result);
 assert.equal(calls.length,count);
 values.serverURL='https://server-b.test';
 values.voiceEnabled=false;values.browserEnabled=false;
 await message({action:'configure',config:values},'options.html');
 assert.equal(hasDocument,true,'拡張はアプリ用途固定なので接続を維持する');
});

test('自己ホストの新版がある場合だけChrome標準の更新確認を要求する',async()=>{
 const source=(await readFile(new URL('./worker.js',import.meta.url),'utf8')).replace(/^import .*\n/gm,'');
 const events={},session={},injected=[];let version='1.2.3',id='id',checks=0,reloads=0,reads=0;
 const chrome={
  storage:{local:{async get(){return {serverURL:''};}},session:{async get(key){return {[key]:session[key]};},async set(values){Object.assign(session,values);}}},
  runtime:{id:'id',getURL:path=>'chrome-extension://id/'+path,getManifest:()=>({version:'1.2.3',update_url:'https://test/chrome-extension/updates.xml'}),reload(){reloads++;},requestUpdateCheck:async()=>{checks++;return {status:'throttled'};},
   onMessage:{addListener:fn=>events.message=fn},onUpdateAvailable:{addListener:fn=>events.update=fn},onInstalled:{addListener:fn=>events.installed=fn},onStartup:{addListener:fn=>events.startup=fn},openOptionsPage:async()=>{}},
  alarms:{onAlarm:{addListener:fn=>events.alarm=fn},create:async()=>{}},action:{onClicked:{addListener(){}}},
  tabs:{query:async()=>[{id:1},{id:2}]},scripting:{executeScript:async args=>{injected.push(args.target.tabId);if(args.target.tabId===1)throw new Error('closed');}},
 };
 runInNewContext(source,{chrome,console,URL,sameOrigin,voiceAnnouncement,panelState,fetch:async(url)=>{assert.equal(url.href,'https://test/chrome-extension/version.json');reads++;return {ok:true,json:async()=>({id,version})};},executeBrowserOperation:async()=>{}});
 const flush=()=>new Promise(resolve=>setImmediate(resolve));const tick=()=>events.alarm({name:'speaker-recover'});
 await flush();tick();await flush();assert.equal(checks,0);assert.equal(reads,1);
 version='1.2.2';tick();await flush();assert.equal(checks,0);
 version='1.2.4';id='wrong';tick();await flush();assert.equal(checks,0);
 id='id';tick();await flush();assert.equal(checks,1);tick();await flush();assert.equal(checks,1);
 version='1.2.5';tick();await flush();assert.equal(checks,2);
 events.update({version});events.update({version});assert.equal(reloads,1);
 events.installed({reason:'update'});await flush();assert.deepEqual(injected,[1,2]);
});

test('snapshotはキャッシュ中のreadyを使わず、同じoriginの生きたOffscreenだけを確認する',async()=>{
 const source=(await readFile(new URL('./worker.js',import.meta.url),'utf8')).replace(/^import .*\n/gm,'');
 const config={serverURL:'https://speaker.test:8081',voiceEnabled:true,browserEnabled:false,deviceKey:'test-key'};
 const stored={speakerState:{text:'既存表示',serverURL:config.serverURL,audioConnection:'online'}};
 const events={};const notices=[];let hasDocument=true,queries=0;let cameraReleased=true;
 let live={serverURL:config.serverURL,audioConnection:'online',connection:'online'};
 const chrome={
  storage:{local:{async get(keys){return {...keys,...config};}},session:{async get(key){return {[key]:stored[key]};},async set(values){Object.assign(stored,values);},async remove(key){delete stored[key];}}},
  runtime:{id:'id',getURL:path=>'chrome-extension://id/'+path,getContexts:async()=>hasDocument?[{}]:[],
   onMessage:{addListener:fn=>events.message=fn},onInstalled:{addListener(){}},onUpdateAvailable:{addListener(){}},onStartup:{addListener(){}},
   async sendMessage(message){if(message.action==='snapshot'){queries++;return live;}return {};},openOptionsPage:async()=>{}},
  action:{onClicked:{addListener(){}}},alarms:{onAlarm:{addListener(){}},create:async()=>{}},
  offscreen:{createDocument:async()=>{hasDocument=true;},closeDocument:async()=>{hasDocument=false;}},
  tabs:{query:async()=>[{id:1,url:'https://speaker.test:8081/'},{id:2,url:'https://speaker.test:8082/'},{id:3,url:'https://other.test/'}],
   sendMessage:async(id,msg)=>{notices.push([id,msg.state]);return {cameraReleased:msg.waitForCameraRelease || msg.checkCameraRelease ? cameraReleased : false};}},
 };
 runInNewContext(source,{chrome,console,URL,sameOrigin,voiceAnnouncement,panelState,executeBrowserOperation:async()=>{}});
 const message=(data,url)=>new Promise(resolve=>events.message({target:'speaker-worker',...data},{id:'id',url},resolve));
 const snap=url=>message({action:'snapshot'},url);
 const same='https://speaker.test:8081/settings';
 assert.deepEqual((await snap(same)).result,{text:'既存表示',voiceStatus:'ready',voiceOrigin:config.serverURL,deviceKey:'test-key',extensionActive:true,cameraInUse:false});
 assert.equal(queries,1);
 assert.deepEqual((await snap('https://speaker.test:8082/')).result,{text:'既存表示'});
 assert.deepEqual((await snap('https://other.test/')).result,{text:'既存表示'});
 assert.equal(queries,1,'別オリジンのタブがOffscreenを照会しない');
 live={...live,audioConnection:'failed'};
 assert.equal((await snap(same)).result.voiceStatus,'unavailable','古いreadyで抑止しない');
 hasDocument=false;
 assert.equal((await snap(same)).result.voiceStatus,'unavailable');
 config.voiceEnabled=false;
 assert.equal((await snap(same)).result.voiceStatus,'unavailable');
 config.cameraEnabled=true;
 hasDocument=true;
 live={serverURL:config.serverURL,audioConnection:'offline',connection:'online',cameraStatus:'on'};
 assert.equal((await snap(same)).result.extensionActive,true);
 assert.equal((await snap(same)).result.cameraInUse,true);
 config.cameraEnabled=false;
 config.browserEnabled=true;
 live={serverURL:config.serverURL,audioConnection:'offline',connection:'offline',browserReady:true};
 assert.equal((await snap(same)).result.extensionActive,true);
 config.browserEnabled=false;
 config.voiceEnabled=true;
 await message({action:'state',state:{text:'更新',serverURL:config.serverURL,audioConnection:'online',connection:'online'}},chrome.runtime.getURL('offscreen.html'));
 assert.deepEqual(notices,[[1,{text:'更新',voiceStatus:'ready',voiceOrigin:config.serverURL,deviceKey:'test-key',extensionActive:true,cameraInUse:false}],[2,{text:'更新'}],[3,{text:'更新'}]]);
 config.voiceEnabled=false; config.cameraEnabled=true;
 const cameraState={serverURL:config.serverURL,connection:'online',cameraStatus:'starting'};
 cameraReleased=false;
 assert.equal((await message({action:'state',state:cameraState,waitForCameraRelease:true},chrome.runtime.getURL('offscreen.html'))).result.cameraReleased,false);
 cameraReleased=true;
 assert.equal((await message({action:'state',state:cameraState,waitForCameraRelease:true},chrome.runtime.getURL('offscreen.html'))).result.cameraReleased,true,'他オリジンは確認を求めない');
 // 初回のブラウザ許可取得前には設定変更や停止要求を送らず、Webのbusyだけ確認する。
 const checked = () => message({action:'configure',config:{...config,cameraEnabled:true},checkCameraRelease:true},chrome.runtime.getURL('options.html'));
 cameraReleased=false;
 assert.equal((await checked()).result.cameraReleased,false);
 cameraReleased=true;
 assert.equal((await checked()).result.cameraReleased,true);

});
