import test from 'node:test'
import assert from 'node:assert/strict'
import { createPeer } from './peer.ts'

test('音声診断はマイクと受信音声の統計のみを取得し、未対応値を0にしない', async () => {
  const original = (globalThis as any).RTCPeerConnection
  let conn: FakePeer
  let stats = new Map<string, any>([
    ['out', {type:'outbound-rtp',kind:'audio',packetsSent:14}],
    ['mic', {type:'media-source',kind:'audio',totalAudioEnergy:0}],
    ['in', {type:'inbound-rtp',kind:'audio',packetsReceived:12,totalSamplesReceived:3840,totalAudioEnergy:0.25}],
    ['in2', {type:'inbound-rtp',mediaType:'audio',packetsReceived:3}],
    ['video', {type:'inbound-rtp',kind:'video',packetsReceived:999}],
  ])
  class FakePeer {
    connectionState = 'connected'
    iceConnectionState = 'connected'
    ontrack: any
    async getStats() { return stats }
    close() {}
    constructor() { conn = this }
  }
  ;(globalThis as any).RTCPeerConnection = FakePeer
  const peer = createPeer(() => assert.fail('診断は通信を送らない'), () => {})
  try {
    conn!.ontrack({track:{kind:'audio'},receiver:{track:{muted:false,readyState:'live'}},streams:[{}]})
    assert.deepEqual(await peer.audioStatus(), {connection:'connected',ice:'connected',track:'live',packetsSent:14,microphoneEnergy:0,packetsReceived:15,totalSamplesReceived:3840,totalAudioEnergy:0.25})
    stats = new Map()
    assert.deepEqual(await peer.audioStatus(), {connection:'connected',ice:'connected',track:'live'})
  } finally {
    peer.stop()
    ;(globalThis as any).RTCPeerConnection = original
  }
})
