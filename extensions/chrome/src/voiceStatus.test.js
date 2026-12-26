import {test} from 'node:test';
import assert from 'node:assert/strict';
import {sameOrigin,voiceAnnouncement,panelState} from './voiceStatus.js';

test('状態は同じサーバーのオリジンで、接続中かどうかを厳密に照合する',()=>{
  const config={serverURL:'https://speaker.test:8081',voiceEnabled:true};
  const state={serverURL:config.serverURL,audioConnection:'online',text:'会話'};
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
  assert.deepEqual(panelState(state,undefined),{text:'会話'});
  assert.deepEqual(panelState(state,'ready',config.serverURL),{text:'会話',voiceStatus:'ready',voiceOrigin:config.serverURL});
});
