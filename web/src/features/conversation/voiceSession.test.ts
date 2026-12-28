import test from 'node:test'
import assert from 'node:assert/strict'
import { createVoiceSession } from './voiceSession.ts'
import { speakerPanelState } from './speakerPanel.ts'
import { bubbleOf, initialSessionState, sessionReducer, type SessionEvent } from './sessionReducer.ts'

// WebSocket・RTCPeerConnection・マイク・タイマーを差し替え、音声接続の出来事の順番を確かめる。
function setup(audioSession?: { type: string }) {
  const saved = { window: (globalThis as any).window, WebSocket: (globalThis as any).WebSocket, RTCPeerConnection: (globalThis as any).RTCPeerConnection, navigator: Object.getOwnPropertyDescriptor(globalThis, 'navigator') }
  const sockets: FakeSocket[] = []
  const peers: FakePeer[] = []
  const timers: { fn: () => void; delay: number }[] = []
  const microphones: { resolve: (stream: any) => void }[] = []
  const stoppedTracks: number[] = []
  const microphoneSessionTypes: (string | undefined)[] = []
  class FakeSocket {
    static OPEN = 1
    readyState = 0
    sent: unknown[] = []
    onopen: (() => void) | null = null
    onmessage: ((event: { data: unknown }) => void) | null = null
    onclose: (() => void) | null = null
    url: string
    constructor(url: string) { this.url = url; sockets.push(this) }
    send(data: string) { this.sent.push(JSON.parse(data)) }
    close() { this.readyState = 3; this.onclose?.() }
    open(version: string | null = 'test-version') { this.readyState = 1; this.onopen?.(); if (version !== null) this.receive({ type: 'frontend_version', version }) }
    receive(message: unknown) { this.onmessage?.({ data: JSON.stringify(message) }) }
  }
  class FakePeer {
    onicecandidate: unknown = null
    ontrack: unknown = null
    onconnectionstatechange: (() => void) | null = null
    oniceconnectionstatechange: (() => void) | null = null
    connectionState: RTCPeerConnectionState = 'new'
    iceConnectionState: RTCIceConnectionState = 'new'
    constructor() { peers.push(this) }
    state(next: RTCPeerConnectionState) { this.connectionState = next; this.onconnectionstatechange?.() }
    closed = false
    addTrack() {}
    async createOffer() { return { type: 'offer', sdp: 'offer-sdp' } }
    async setLocalDescription() {}
    close() { this.closed = true }
  }
  ;(globalThis as any).window = {
    location: { origin: 'http://localhost:8081' },
    setTimeout: (fn: () => void, delay: number) => timers.push({ fn, delay }),
    clearTimeout: () => {},
  }
  ;(globalThis as any).WebSocket = FakeSocket
  ;(globalThis as any).RTCPeerConnection = FakePeer
  Object.defineProperty(globalThis, 'navigator', {
    configurable: true,
    value: { audioSession, mediaDevices: { getUserMedia: () => { microphoneSessionTypes.push(audioSession?.type); return new Promise(resolve => microphones.push({ resolve })) } } },
  })
  const stream = (id: number) => ({ getTracks: () => [{ stop: () => stoppedTracks.push(id) }], getAudioTracks: () => [{}] })
  return {
    sockets, peers, timers, microphones, stoppedTracks, stream, microphoneSessionTypes,
    restore() {
      ;(globalThis as any).window = saved.window
      ;(globalThis as any).WebSocket = saved.WebSocket
      ;(globalThis as any).RTCPeerConnection = saved.RTCPeerConnection
      if (saved.navigator) Object.defineProperty(globalThis, 'navigator', saved.navigator)
    },
  }
}

const flush = () => new Promise(resolve => setTimeout(resolve, 0))

test('バージョンが一致したらマイクを取って offer を送り、届いたメッセージを出来事とログに渡す', async () => {
  const env = setup()
  const events: string[] = []
  const raw: unknown[] = []
  try {
    const session = createVoiceSession({ initialVolume: 1, frontendVersion: 'test-version', onVersionMismatch: () => {}, onEvent: (event: SessionEvent) => events.push(event.type), onRawMessage: (message) => raw.push(message) })
    session.connect()
    assert.equal(env.sockets[0].url, 'ws://localhost:8081/ws/chat')
    env.sockets[0].open()
    env.microphones[0].resolve(env.stream(1))
    await flush()
    assert.deepEqual(env.sockets[0].sent, [{ type: 'webrtc.offer', sdp: 'offer-sdp' }])
    env.sockets[0].receive({ type: 'speech_start' })
    env.sockets[0].receive({ type: 'webrtc.ice', candidate: { candidate: 'x' } })
    assert.deepEqual(events, ['connecting', 'open', 'mic_ready', 'message'])
    assert.equal(raw.length, 3)
    session.disconnect()
  } finally { env.restore() }
})

test('対応ブラウザはマイク取得前に音声通話用セッションを指定する', async () => {
  const audioSession = {type: 'auto'}
  const env = setup(audioSession)
  try {
    const session = createVoiceSession({ initialVolume: 1, frontendVersion: 'test-version', onVersionMismatch: () => {}, onEvent: () => {}, onRawMessage: () => {} })
    session.connect()
    env.sockets[0].open()
    assert.deepEqual(env.microphoneSessionTypes, ['play-and-record'])
    env.microphones[0].resolve(env.stream(1))
    await flush()
    assert.deepEqual(env.sockets[0].sent, [{ type: 'webrtc.offer', sdp: 'offer-sdp' }])
    session.disconnect()
    assert.equal(audioSession.type, 'auto')
  } finally { env.restore() }
})

test('閉じたら 1 秒から倍々で 10 回までつなぎ直す', () => {
  const env = setup()
  const events: string[] = []
  try {
    const session = createVoiceSession({ initialVolume: 1, frontendVersion: 'test-version', onVersionMismatch: () => {}, onEvent: (event) => events.push(event.type), onRawMessage: () => {} })
    session.connect()
    for (let i = 0; i < 11; i++) {
      env.sockets.at(-1)!.close()
      if (env.timers[i]) env.timers[i].fn()
    }
    assert.deepEqual(env.timers.map(timer => timer.delay), [1000, 2000, 4000, 8000, 16000, 32000, 64000, 128000, 256000, 512000])
    assert.equal(env.sockets.length, 11)
    // 諦めた後に connect を呼んだら、すぐ接続し直す。
    session.connect()
    assert.equal(env.sockets.length, 12)
    assert.deepEqual(events.slice(-1), ['connecting'])
  } finally { env.restore() }
})

test('切断した後に取れたマイクは止め、出来事を出さない。disconnect は何度呼んでもよい', async () => {
  const env = setup()
  const events: string[] = []
  try {
    const session = createVoiceSession({ initialVolume: 1, frontendVersion: 'test-version', onVersionMismatch: () => {}, onEvent: (event) => events.push(event.type), onRawMessage: () => {} })
    session.connect()
    env.sockets[0].open()
    session.disconnect()
    session.disconnect()
    env.microphones[0].resolve(env.stream(7))
    await flush()
    assert.deepEqual(env.stoppedTracks, [7])
    assert.deepEqual(events, ['connecting', 'open', 'disconnected', 'disconnected'])
    // 切断した後は、つなぎ直さない。
    assert.equal(env.timers.length, 0)
  } finally { env.restore() }
})

test('接続し直した後に、前の接続のマイクが取れても無視する', async () => {
  const env = setup()
  const events: string[] = []
  try {
    const session = createVoiceSession({ initialVolume: 1, frontendVersion: 'test-version', onVersionMismatch: () => {}, onEvent: (event) => events.push(event.type), onRawMessage: () => {} })
    session.connect()
    env.sockets[0].open()
    session.connect()
    env.sockets[1].open()
    env.microphones[0].resolve(env.stream(1))
    env.microphones[1].resolve(env.stream(2))
    await flush()
    assert.deepEqual(env.stoppedTracks, [1])
    assert.deepEqual(events, ['connecting', 'open', 'connecting', 'open', 'mic_ready'])
    assert.deepEqual(env.sockets[0].sent, [])
    session.disconnect()
  } finally { env.restore() }
})

test('接続を試みるたびに beforeConnect を呼び、端末の選択と名前の変更は開いているソケットに送る', () => {
  const env = setup()
  let refreshed = 0
  try {
    const session = createVoiceSession({ initialVolume: 1, frontendVersion: 'test-version', onVersionMismatch: () => {}, onEvent: () => {}, onRawMessage: () => {}, beforeConnect: () => refreshed++ })
    session.connect()
    // 開く前の操作は送らずに捨てる。
    session.selectDisplay('SE')
    env.sockets[0].open()
    session.selectDisplay('16e')
    session.setDisplayName('寝室')
    assert.deepEqual(env.sockets[0].sent, [{ type: 'select_display', name: '16e', manual: true }, { type: 'set_display_name', name: '寝室' }])
    // 自動でつなぎ直すときも呼ぶ。
    env.sockets[0].close()
    env.timers[0].fn()
    assert.equal(refreshed, 2)
    session.disconnect()
  } finally { env.restore() }
})

test('接続や再接続でサーバーの手動選択を上書きしない', () => {
  const env = setup()
  try {
    const session = createVoiceSession({ initialVolume: 1, frontendVersion: 'test-version', onVersionMismatch: () => {}, onEvent: () => {}, onRawMessage: () => {} })
    session.connect()
    const socket = env.sockets[0]
    socket.open()
    socket.receive({ type: 'displays', displays: [{ name: '先客', self: false, active: true }] })
    assert.deepEqual(socket.sent, [])
    const own = { type: 'displays', displays: [{ name: 'この端末', self: true, active: false }] }
    socket.receive(own)
    socket.receive(own)
    assert.deepEqual(socket.sent, [])
    socket.close()
    env.timers[0].fn()
    env.sockets[1].open()
    env.sockets[1].receive(own)
    assert.deepEqual(env.sockets[1].sent, [])
    session.disconnect()
  } finally { env.restore() }
})

test('接続時に自分が選択済みなら余分な選択要求を送らない', () => {
  const env = setup()
  try {
    const session = createVoiceSession({ initialVolume: 1, frontendVersion: 'test-version', onVersionMismatch: () => {}, onEvent: () => {}, onRawMessage: () => {} })
    session.connect()
    env.sockets[0].open()
    env.sockets[0].receive({ type: 'displays', displays: [{ name: 'この端末', self: true, active: true }] })
    env.sockets[0].receive({ type: 'displays', displays: [{ name: 'この端末', self: true, active: false }] })
    assert.deepEqual(env.sockets[0].sent, [])
    session.disconnect()
  } finally { env.restore() }
})

test('接続ごとにバージョンを確認し、不一致ならマイクを取らず一度だけ更新を依頼する', () => {
  const env = setup()
  let reloads = 0
  const events: string[] = []
  try {
    const session = createVoiceSession({ initialVolume: 1, frontendVersion: 'test-version', onVersionMismatch: () => reloads++, onEvent: event => events.push(event.type), onRawMessage: () => {} })
    session.connect()
    env.sockets[0].open(null)
    assert.equal(env.microphones.length, 0)
    assert.deepEqual(events, ['connecting'])
    env.sockets[0].receive({ type: 'frontend_version', version: 'test-version' })
    env.sockets[0].receive({ type: 'frontend_version', version: 'test-version' })
    assert.equal(env.microphones.length, 1)
    assert.equal(reloads, 0)
    env.sockets[0].close()
    env.timers[0].fn()
    env.sockets[1].open('next-version')
    env.sockets[1].receive({ type: 'frontend_version', version: 'next-version' })
    assert.equal(reloads, 1)
    assert.equal(env.microphones.length, 1)
    assert.equal(env.timers.length, 1)
    assert.deepEqual(events, ['connecting', 'open', 'closed', 'connecting'])
    session.disconnect()
  } finally { env.restore() }
})

test('開発用の画面はビルド済みサーバーにも接続できる', () => {
  const env = setup()
  try {
    const session = createVoiceSession({ initialVolume: 1, frontendVersion: '', onVersionMismatch: () => assert.fail('開発画面は更新しません'), onEvent: () => {}, onRawMessage: () => {} })
    session.connect()
    env.sockets[0].open('production-version')
    assert.equal(env.microphones.length, 1)
    session.disconnect()
  } finally { env.restore() }
})


test('再接続を待つ間にも旧ソケットの再生通知で吹き出しを戻さない', () => {
  const env = setup()
  let state = initialSessionState()
  const session = createVoiceSession({ initialVolume: 1, frontendVersion: 'test-version', onVersionMismatch: () => {},
    onEvent: event => { state = sessionReducer(state, event) }, onRawMessage: () => {} })
  try {
    session.connect()
    const oldSocket = env.sockets[0]
    oldSocket.open()
    oldSocket.receive({ type: 'playback_progress', generation_id: 4, text: '前の応答' })
    assert.equal(bubbleOf(state).assistant, '前の応答')
    oldSocket.close()
    assert.equal(bubbleOf(state).visible, false)
    oldSocket.receive({ type: 'playback_progress', generation_id: 4, text: '遅れた応答' })
    assert.equal(bubbleOf(state).visible, false)
    env.timers[0].fn()
    env.sockets[1].open()
    oldSocket.receive({ type: 'playback_progress', generation_id: 4, text: '再接続後に届いた旧応答' })
    env.sockets[1].receive({ type: 'playback_progress', generation_id: 1, text: '新しい応答' })
    assert.equal(bubbleOf(state).assistant, '新しい応答')
  } finally {
    session.disconnect()
    env.restore()
  }
})

test('画面の操作は会話のソケットで送り、切断中の操作は再接続後にも送らない', () => {
  const env = setup()
  const raw: unknown[] = []
  const session = createVoiceSession({ initialVolume: 1, frontendVersion: 'test-version', onVersionMismatch: () => {},
    onEvent: () => {}, onRawMessage: message => raw.push(message) })
  try {
    session.connect()
    env.sockets[0].open()
    const watch = { type: 'watch_resource', resource: 'shell.status' }
    session.send(watch)
    const theme = { type: 'theme', mode: 'dark' }
    env.sockets[0].receive(theme)
    assert.deepEqual(env.sockets[0].sent, [watch])
    assert.deepEqual(raw.at(-1), theme)
    assert.equal(env.sockets.length, 1)
    session.disconnect()
    session.send({ type: 'set_theme', mode: 'light' })
    session.connect()
    env.sockets[1].open()
    assert.deepEqual(env.sockets[1].sent, [])
    assert.ok(env.sockets.every(socket => socket.url.endsWith('/ws/chat')))
  } finally {
    session.disconnect()
    env.restore()
  }
})

test('画面接続が生きたまま音声接続だけ失敗したら、同じソケットで音声を再接続する', async () => {
  const env = setup()
  try {
    const events: string[] = []
    const session = createVoiceSession({ initialVolume: 1, frontendVersion: 'test-version', onVersionMismatch: () => {}, onEvent: (event) => events.push(event.type), onRawMessage: () => {} })
    session.connect()
    const socket = env.sockets[0]
    socket.open()
    env.microphones[0].resolve(env.stream(1))
    await flush()
    env.peers[0].state('connected')
    env.peers[0].state('disconnected')
    assert.equal(env.timers.length, 0, '一時的な切断ではすぐやり直さない')
    env.peers[0].state('failed')
    assert.equal(env.timers.length, 1, '音声接続の失敗を検知する')
    assert.equal(env.timers[0].delay, 1000)
    assert.equal(env.peers[0].closed, true)
    assert.deepEqual(env.stoppedTracks, [1])
    assert.equal(env.sockets.length, 1)
    assert.equal(socket.readyState, 1)
    assert.equal(events.at(-1), 'mic_failed')
    env.timers[0].fn()
    env.microphones[1].resolve(env.stream(2))
    await flush()
    assert.equal(env.peers.length, 2)
    assert.equal(socket.sent.filter((m:any) => m.type === 'webrtc.offer').length, 2)
    assert.equal(env.sockets.length, 1)
    env.peers[1].state('connected')
    env.peers[1].state('failed')
    assert.equal(env.timers[1].delay, 1000, '成功後は試行回数をリセット')
    session.disconnect()
    env.timers[1].fn()
    assert.equal(env.peers.length, 2, '手動切断後は再接続しない')
  } finally { env.restore() }
})

test('音声再接続にも上限があり、画面ソケットが閉じたら予約を破棄する', async () => {
  const env = setup()
  try {
    const session = createVoiceSession({ initialVolume: 1, frontendVersion: 'test-version', onVersionMismatch: () => {}, onEvent: () => {}, onRawMessage: () => {} })
    session.connect()
    env.sockets[0].open()
    for (let i = 0; i <= 10; i++) {
      env.microphones[i].resolve(env.stream(i))
      await flush()
      env.peers[i].state('failed')
      if (i < 10) env.timers[i].fn()
    }
    assert.deepEqual(env.timers.map(t => t.delay), [1000, 2000, 4000, 8000, 16000, 32000, 64000, 128000, 256000, 512000])
    assert.equal(env.sockets.length, 1)
    assert.equal(env.peers.length, 11)
    session.disconnect()
    session.connect()
    env.sockets[1].open()
    env.microphones[11].resolve(env.stream(11))
    await flush()
    env.peers[11].iceConnectionState = 'failed'
    env.peers[11].oniceconnectionstatechange?.()
    assert.equal(env.timers[10].delay, 1000)
    env.sockets[1].close()
    env.timers[10].fn()
    assert.equal(env.peers.length, 12, '古い画面接続で音声を再開しない')
    session.disconnect()
  } finally { env.restore() }
})

test('常時接続の再試行方針は10回を超えて続け、手動停止で終了する', () => {
  const env = setup()
  const session = createVoiceSession({ initialVolume: 1, frontendVersion: '', onVersionMismatch() {}, onEvent() {}, onRawMessage() {}, retryDelay: () => 30_000 })
  try {
    session.connect()
    for (let i = 0; i < 12; i++) {
      env.sockets[i].close()
      assert.equal(env.timers[i].delay, 30_000)
      env.timers[i].fn()
    }
    assert.equal(env.sockets.length, 13)
    session.disconnect()
    env.sockets[12].close()
    assert.equal(env.timers.length, 12)
  } finally { env.restore() }
})

test('拡張へ委譲するページはWS・表示を保ち、マイクもpeerも選択要求も送らない', () => {
  const env = setup()
  const raw: unknown[] = []
  let state = initialSessionState()
  const session = createVoiceSession({ initialVolume: 1, audioSource: 'checking', frontendVersion: 'test-version', onVersionMismatch() {},
    onEvent(event) { state = sessionReducer(state, event) }, onRawMessage(message) { raw.push(message) } })
  try {
    session.connect()
    const socket = env.sockets[0]
    socket.open()
    session.setAudioSource('extension')
    socket.receive({ type:'displays', displays:[{ name:'Chrome拡張', active:true, self:false },{ name:'履歴上の自分', active:false, self:true }] })
    const whiteboard = { type:'whiteboard', blocks:[{type:'markdown',text:'表示専用'}] }
    socket.receive(whiteboard)
    assert.deepEqual(raw.at(-1),whiteboard)
    assert.equal(state.connection,'online')
    assert.equal(state.audioSource,'extension')
    assert.equal(state.audioConnection,'offline')
    assert.equal(env.microphones.length,0)
    assert.equal(env.peers.length,0)
    assert.equal(env.sockets.length,1)
    assert.deepEqual(socket.sent,[])
    session.selectDisplay('Chrome拡張')
    assert.deepEqual(socket.sent,[{type:'select_display',name:'Chrome拡張',manual:true}])
  } finally { session.disconnect(); env.restore() }
})

test('判定後に通常へ戻ると同じWSでpeerを一度だけ開始し、選択はサーバーに任せる', async () => {
  const env = setup()
  let state = initialSessionState()
  const session = createVoiceSession({ initialVolume:1,audioSource:'checking',frontendVersion:'test-version',onVersionMismatch(){},
    onEvent(event){state=sessionReducer(state,event)},onRawMessage(){} })
  try {
    session.connect()
    const socket = env.sockets[0]
    socket.open()
    session.setAudioSource('local')
    session.setAudioSource('local')
    assert.equal(env.microphones.length,1)
    env.microphones[0].resolve(env.stream(1))
    await flush()
    socket.receive({type:'displays',displays:[{name:'別端末',active:true,self:false},{name:'自分',active:false,self:true}]})
    socket.receive({type:'displays',displays:[{name:'別端末',active:true,self:false},{name:'自分',active:false,self:true}]})
    assert.deepEqual(socket.sent,[{type:'webrtc.offer',sdp:'offer-sdp'}])
    env.peers[0].state('connected')
    assert.equal(state.audioConnection,'online')
    assert.equal(state.audioSource,'local')
    assert.equal(env.sockets.length,1)
  } finally {session.disconnect();env.restore()}
})

test('後から拡張が利用できたら音声だけを切断し、表示WSを維持する。拡張停止後は一度だけ復帰', async () => {
  const env = setup()
  let state = initialSessionState()
  const session = createVoiceSession({initialVolume:1,frontendVersion:'test-version',onVersionMismatch(){},
    onEvent(event){state=sessionReducer(state,event)},onRawMessage(){} })
  try {
    session.connect()
    const old = env.sockets[0];old.open()
    env.microphones[0].resolve(env.stream(1));await flush()
    env.peers[0].state('connected')
    session.setAudioSource('extension')
    assert.equal(old.readyState,1)
    assert.equal(env.peers[0].closed,true)
    assert.deepEqual(env.stoppedTracks,[1])
    const display = old
    display.receive({type:'displays',displays:[{name:'拡張',active:true,self:false}]})
    assert.equal(env.microphones.length,1)
    assert.equal(state.audioSource,'extension')
    assert.equal(state.audioConnection,'offline')
    assert.deepEqual(display.sent,[{type:'webrtc.offer',sdp:'offer-sdp'},{type:'webrtc.close'}])
    session.setAudioSource('checking')
    session.setAudioSource('local')
    session.setAudioSource('local')
    assert.equal(env.sockets.length,1)
    assert.equal(env.microphones.length,2)
    env.microphones[1].resolve(env.stream(2));await flush()
    display.receive({type:'displays',displays:[{name:'拡張',active:true,self:false},{name:'Web',active:false,self:true}]})
    assert.deepEqual(display.sent,[{type:'webrtc.offer',sdp:'offer-sdp'},{type:'webrtc.close'},{type:'webrtc.offer',sdp:'offer-sdp'}])
    session.disconnect()
    session.setAudioSource('extension')
    session.setAudioSource('local')
    assert.equal(env.sockets.length,1,'手動切断を拡張状態の変化で解除しない')
  } finally {session.disconnect();env.restore()}
})

test('マイク許可の応答待ちで委譲された場合、遅れて取得したマイクを閉じofferしない', async () => {
  const env = setup()
  const session = createVoiceSession({initialVolume:1,frontendVersion:'test-version',onVersionMismatch(){},onEvent(){},onRawMessage(){}})
  try {
    session.connect()
    const old=env.sockets[0];old.open()
    session.setAudioSource('extension')
    env.microphones[0].resolve(env.stream(1));await flush()
    assert.deepEqual(env.stoppedTracks,[1])
    assert.deepEqual(old.sent,[{type:'webrtc.close'}])
    assert.equal(env.sockets.length,1)
    assert.equal(env.microphones.length,1)
  } finally {session.disconnect();env.restore()}
})

// #494/#502/#577/#672: 長時間開いたページで、表示期限・古い通知・
// 音声切断・拡張との音声担当切替が交互に起きても状態を持ち越さない。
test('12時間の音声担当切替とタイマー遅延を経ても古い吹き出しや二重のマイクが残らない', async () => {
  const env = setup()
  let now = Date.UTC(2026, 0, 1)
  let state = initialSessionState()
  const session = createVoiceSession({ initialVolume: 1, frontendVersion: 'test-version',
    onVersionMismatch() {}, onEvent(event) { state = sessionReducer(state, { ...event, receivedAt: now }) },
    onRawMessage() {} })
  const panel = () => speakerPanelState(state, undefined, 'light')
  const toolRecord = (id: string) => ({
    id, role: 'tool', source: 'fixture', title: id, text: '本文は表示しない',
    user_already_knows: false, created_at: new Date(now).toISOString(),
  })
  const giveMic = async () => {
    const index = env.microphones.length - 1
    env.microphones[index].resolve(env.stream(index))
    await flush()
    env.peers.at(-1)!.state('connected')
  }
  try {
    session.connect()
    env.sockets.at(-1)!.open()
    await giveMic()
    for (let cycle=0; cycle<6; cycle++) {
      now += 2 * 60 * 60 * 1000
      const audioSocket = env.sockets.at(-1)!
      const previousTool = toolRecord('tool-' + cycle)
      audioSocket.receive({ type: 'user_utterance', generation_id: cycle * 3 + 1, text: '質問-' + cycle })
      audioSocket.receive({ type: 'conversation_records', records: [previousTool] })
      audioSocket.receive({ type: 'playback_progress', generation_id: cycle * 3 + 2, segment_id: 'first', text: '回答-' + cycle })
      audioSocket.receive({ type: 'playback_progress', generation_id: cycle * 3 + 2, end: true })
      assert.equal(panel().text, '回答-' + cycle)
      assert.deepEqual(panel().events.map(event => event.id), [previousTool.id])
      const oldTimer = state
      assert.equal(oldTimer.bubbleExpiresAt, now + 3000)

      // 次の会話が始まった後に、古い吹き出しの期限通知が遅れて届く。
      now += 2000
      audioSocket.receive({ type: 'user_utterance', generation_id: cycle * 3 + 3, text: '次の質問-' + cycle })
      now += 1001
      state = sessionReducer(state, { type: 'bubble_timeout', bubble: oldTimer, receivedAt: now })
      assert.equal(panel().utterance, '次の質問-' + cycle)
      // 応答のない発話の表示期限も超え、検出と重複通知だけが届く。
      now += 31_000
      audioSocket.receive({ type: 'speech_start' })
      audioSocket.receive({ type: 'speech_end' })
      audioSocket.receive({ type: 'conversation_records', records: [previousTool] })
      assert.equal(bubbleOf(state).visible, false)
      assert.equal(panel().text, '')
      assert.deepEqual(panel().events, [])

      // 音声Peerの切断・再試行待ちと拡張の起動が重なる。
      const offersBefore = audioSocket.sent.filter((msg:any)=>msg.type==='webrtc.offer').length
      const oldPeer = env.peers.at(-1)!
      oldPeer.state('failed')
      const oldRetry = env.timers.at(-1)!
      session.setAudioSource('extension')
      const displaySocket = env.sockets.at(-1)!
      assert.equal(displaySocket, audioSocket)
      const micCount = env.microphones.length
      oldRetry.fn()  // 取り消し済みのPeer再接続タイマー
      oldPeer.state('closed')
      // 音声接続だけ閉じても表示用接続は維持され、古いPeerは復帰しない。
      assert.equal(panel().text, '')
      assert.equal(env.microphones.length, micCount)
      assert.equal(state.audioSource, 'extension')
      assert.equal(state.connection, 'online')
      assert.equal((displaySocket.sent.at(-1) as any).type, 'webrtc.close')
      assert.equal(env.peers.every(peer => peer.closed), true)
      displaySocket.receive({ type: 'conversation_records', records: [previousTool] })
      assert.deepEqual(panel().events, [])
      assert.equal(state.records.size, cycle + 1)

      // 拡張停止後は同じ表示用ソケットで音声を一度だけ取得する。
      session.setAudioSource('local')
      session.setAudioSource('local')
      assert.equal(env.microphones.length, micCount+1)
      await giveMic()
      assert.equal(state.audioSource, 'local')
      assert.equal(state.audioConnection, 'online')
      assert.equal(displaySocket.sent.filter((msg:any)=>msg.type==='webrtc.offer').length, offersBefore + 1)
      assert.equal(env.peers.filter(peer=>!peer.closed).length, 1)
    }
    session.disconnect()
    assert.equal(env.peers.every(peer=>peer.closed), true)
    assert.equal(new Set(env.stoppedTracks).size, env.microphones.length)
    assert.equal(env.stoppedTracks.length, env.microphones.length)
  } finally {
    session.disconnect()
    env.restore()
  }
})

test('表示専用から明示的に音声ONにしたときだけpeerを開始し、OFFでマイクを止める', async () => {
  const audioSession = {type: 'auto'}
  const env = setup(audioSession)
  let state = initialSessionState()
  const session = createVoiceSession({ initialVolume: 1, audioSource: 'disabled', frontendVersion: 'test-version',
    onVersionMismatch() {}, onEvent(event) { state = sessionReducer(state, event) }, onRawMessage() {} })
  try {
    session.connect()
    const display = env.sockets[0]
    display.open()
    display.receive({ type: 'displays', displays: [{ name: '別端末', active: true, self: false }] })
    display.receive({ type: 'conversation_records', records: [{ id: 'text', role: 'user_post', source: 'text_input', text: '質問', created_at: '2026-01-01T00:00:00Z' }] })
    assert.equal(state.records.size, 1)
    assert.equal(env.microphones.length, 0)
    assert.deepEqual(display.sent, [])
    session.setAudioSource('local')
    env.microphones[0].resolve(env.stream(1))
    await flush()
    display.receive({ type: 'displays', displays: [{ name: '別端末', active: true, self: false }, { name: 'Web', active: false, self: true }] })
    assert.deepEqual(display.sent, [{ type: 'webrtc.offer', sdp: 'offer-sdp' }])
    session.setAudioSource('disabled')
    assert.equal(audioSession.type, 'auto')
    assert.deepEqual(env.stoppedTracks, [1])
    assert.equal(display.readyState, 1)
    display.receive({ type: 'displays', displays: [{ name: '別端末', active: true, self: false }] })
    assert.equal(env.microphones.length, 1)
    assert.deepEqual(display.sent, [{ type: 'webrtc.offer', sdp: 'offer-sdp' }, { type: 'webrtc.close' }])
    assert.equal(env.sockets.length, 1)
    assert.equal(state.audioSource, 'disabled')
    assert.equal(state.records.size, 1)
  } finally { session.disconnect(); env.restore() }
})

test('表示専用接続は音声再試行上限と独立して自動再接続し、履歴通知を受け取る', () => {
  const env = setup()
  const raw: unknown[] = []
  try {
    const session = createVoiceSession({ initialVolume: 1, audioSource: 'disabled', frontendVersion: 'test-version',
      onVersionMismatch: () => {}, onEvent: () => {}, onRawMessage: m => raw.push(m),
      socketRetryDelay: attempt => Math.min(30_000, 1000 * 2 ** Math.min(attempt - 1, 5)) })
    session.connect()
    for (let i = 0; i < 13; i++) {
      env.sockets.at(-1)!.close()
      env.timers[i].fn()
    }
    assert.equal(env.sockets.length, 14)
    assert.deepEqual(env.timers.slice(0, 6).map(timer => timer.delay), [1000, 2000, 4000, 8000, 16000, 30000])
    env.sockets.at(-1)!.open()
    env.sockets.at(-1)!.receive({ type: 'conversation_records', records: [] })
    assert.deepEqual(raw.at(-1), { type: 'conversation_records', records: [] })
    assert.equal(env.microphones.length, 0)
    session.disconnect()
  } finally { env.restore() }
})
