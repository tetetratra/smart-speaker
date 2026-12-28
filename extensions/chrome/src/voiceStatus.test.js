import {test} from 'node:test';
import assert from 'node:assert/strict';
import {sameOrigin,voiceAnnouncement,panelState} from './voiceStatus.js';

test('状態は同じサーバーのオリジンで、接続中かどうかを厳密に照合する',()=>{
  const config={serverURL:'https://speaker.test:8081',voiceEnabled:true};
  const state={serverURL:config.serverURL,audioConnection:'online',connection:'online',text:'会話'};
  assert.equal(sameOrigin(config.serverURL,config.serverURL+'/settings'),true);
  assert.equal(voiceAnnouncement(config,state,config.serverURL+'/settings'),'ready');
  assert.equal(voiceAnnouncement(config,state,'https://speaker.test:8082/settings'),undefined);
  assert.equal(voiceAnnouncement(config,state,'http://speaker.test:8081/settings'),undefined);
  assert.equal(voiceAnnouncement(config,state,'https://other.test'),undefined);
  assert.equal(voiceAnnouncement(config,{...state,serverURL:'https://other.test'},config.serverURL),'unavailable');
  assert.equal(voiceAnnouncement(config,{...state,audioConnection:'connecting'},config.serverURL),'pending');
  assert.equal(voiceAnnouncement(config,{...state,audioConnection:'failed'},config.serverURL),'unavailable');
  assert.equal(voiceAnnouncement(config,undefined,config.serverURL),'unavailable');
  assert.equal(voiceAnnouncement({...config,voiceEnabled:false},state,config.serverURL),'unavailable');
  assert.deepEqual(panelState(state,config,'https://other.test',state),{text:'会話'});
  assert.deepEqual(panelState(state,config,config.serverURL,state),{text:'会話',voiceStatus:'ready',voiceOrigin:config.serverURL,extensionActive:true,cameraInUse:false});
});

test('音声がOFFでもブラウザ操作またはカメラの実接続を表示し、古いキャッシュは使わない',()=>{
 const config={serverURL:'https://speaker.test',voiceEnabled:false,browserEnabled:true,cameraEnabled:true};
 const state={serverURL:config.serverURL,audioConnection:'offline',connection:'online',browserReady:true,cameraStatus:'on',text:'会話'};
 assert.deepEqual(panelState(state,config,config.serverURL,state),{text:'会話',voiceStatus:'unavailable',voiceOrigin:config.serverURL,extensionActive:true,cameraInUse:true});
 assert.equal(panelState(state,{...config,cameraEnabled:false},config.serverURL,state).cameraInUse,false);
 assert.equal(panelState(state,{...config,cameraEnabled:false},config.serverURL,state).extensionActive,true);
 assert.equal(panelState(state,{...config,browserEnabled:false},config.serverURL,state).extensionActive,true);
 assert.equal(panelState(state,config,config.serverURL,undefined).extensionActive,false);
 assert.equal(panelState(state,config,config.serverURL,undefined).cameraInUse,false);
 assert.equal(panelState(state,config,'https://other.test',state).cameraInUse,undefined);
});
