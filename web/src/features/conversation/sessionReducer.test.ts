import test from 'node:test'
import assert from 'node:assert/strict'
import { bubbleOf, bubbleTimeoutMs, initialSessionState, sessionReducer, type SessionEvent, type SessionState } from './sessionReducer.ts'
import { historyEntries } from '../whiteboard/history.ts'

test('HTTPの入力と頭脳AIの返答は両方とも会話履歴に残し、音声の吹き出しを変えない', () => {
  const state = run(userRecords(['音声の質問', 3]))
  const exchange = message({ type: 'conversation_records', records: [
    { ...record('http-input', 'user_post', '外部AIからの質問', 0), source: 'http' },
    { ...record('brain-reply', 'background', '頭脳AIの返答', 0), source: 'brain' },
  ] })
  const next = sessionReducer(state, exchange)
  assert.equal(bubbleOf(next).user, '音声の質問')
  assert.equal(next.waitingForResponse, state.waitingForResponse)
  assert.deepEqual(historyEntries(next.records.values()).map(entry => entry.kind === 'inbound' && [entry.name, entry.text]), [
    ['http', '外部AIからの質問'], ['brain', '頭脳AIの返答'],
  ])
  assert.equal(sessionReducer(next, exchange).records.size, 2)
})
import type { ConversationRecord } from './protocol.ts'

const expiry = (state: SessionState): SessionEvent => ({
  type: 'bubble_timeout', bubble: state,
})
const message = (value: any): SessionEvent => ({ type: 'message', message: value })
const run = (...events: SessionEvent[]) => events.reduce(sessionReducer, initialSessionState())
const record = (id: string, role: string, text: string, _formerGeneration = 0): ConversationRecord =>
  ({ id, role, text, source: role === 'user' ? 'user' : 'set_whiteboard', created_at: '2026-11-22T00:00:00Z' })
const userRecords = ([text, generation]: [string, number]) =>
  message({ type: 'user_utterance', text, generation_id: generation })
const progress = (generation: number, text?: string, end = false) =>
  message({ type: 'playback_progress', generation_id: generation, segment_id: `s-${text ?? ''}`, text, end })

test('AIの返答を待たずユーザーの文字起こしだけでも表示する', () => {
  assert.deepEqual(bubbleOf(run(userRecords(['こんにちは', 1]))), { user: 'こんにちは', assistant: '', speech: undefined, visible: true })
})

test('遅れて届く旧世代の文字起こしで現在の吹き出しを上書きしない', () => {
  const state = run(userRecords(['昔の会話', 1]), userRecords(['今の会話', 2]), userRecords(['遅延した昔の文字起こし', 1]))
  assert.equal(bubbleOf(state).user, '今の会話')
  assert.equal(bubbleOf(initialSessionState()).visible, false)
})

test('発話と読み上げは、それぞれ新しい文章が届いたときに置き換える', () => {
  let state = run(progress(2, '最初の読み上げ区間。'))
  assert.deepEqual([bubbleOf(state).user, bubbleOf(state).assistant], ['', '最初の読み上げ区間。'])
  state = [progress(2, '次の読み上げ区間。'), userRecords(['質問', 2])].reduce(sessionReducer, state)
  assert.deepEqual([bubbleOf(state).user, bubbleOf(state).assistant], ['質問', '次の読み上げ区間。'])
  state = sessionReducer(state, userRecords(['次の質問', 3]))
  assert.deepEqual([bubbleOf(state).user, bubbleOf(state).assistant], ['次の質問', '次の読み上げ区間。'])
})

test('世代のない発話は、ほかに世代がなければそのまま出す', () => {
  assert.equal(bubbleOf(run(userRecords(['一つ目', 0]), userRecords(['二つ目', 0]))).user, '二つ目')
})

test('古い世代の読み上げは捨て、表示済みの文章は次の読み上げまで残す', () => {
  const shown: string[] = []
  const speaking: boolean[] = []
  let state = initialSessionState()
  const step = (event: SessionEvent) => {
    const before = state
    state = sessionReducer(state, event)
    if (state.speech !== before.speech && state.speech) shown.push(state.speech.text)
    if (state.speaking !== before.speaking) speaking.push(state.speaking)
  }
  step(progress(1, '旧応答'))
  step(message({ type: 'playback_stop', generation_id: 2 }))
  assert.equal(state.speech?.text, '旧応答')
  step(progress(1, '遅れた旧応答'))
  step(progress(2, '新応答'))
  step(message({ type: 'playback_stop', generation_id: 1 }))
  step(progress(1, undefined, true))
  assert.deepEqual(shown, ['旧応答', '新応答'])
  assert.deepEqual(speaking, [true, false, true])
  assert.equal(state.speech?.text, '新応答')
  step(progress(2, undefined, true))
  assert.equal(state.speaking, false)
})

test('同じ世代の playback_stop でも読み上げ中の印を消す', () => {
  // サーバーは新しい世代を始めるとき、その世代の playback_stop を送る。ほかのメッセージで先に世代が進んでいても止める。
  const state = run(progress(1, '応答'), message({ type: 'speech_start', generation_id: 2 }), progress(1, undefined), message({ type: 'playback_stop', generation_id: 2 }))
  assert.equal(state.speaking, false)
  assert.equal(state.speech?.text, '応答')
})

test('今の世代の発話が届いたら認識を完了にする', () => {
  let state = run({ type: 'open' }, { type: 'mic_ready' }, message({ type: 'speech_start' }))
  assert.deepEqual([state.mic, state.recognition], ['detecting', 'recognizing'])
  state = sessionReducer(state, message({ type: 'speech_end' }))
  assert.deepEqual([state.mic, state.recognition], ['idle', 'finalizing'])
  state = sessionReducer(state, userRecords(['こんにちは', 1]))
  assert.deepEqual([state.mic, state.recognition, state.generation], ['idle', 'done', 1])
  state = sessionReducer(state, message({ type: 'realtime_status', status: 'error' }))
  assert.equal(state.recognition, 'error')
})

test('履歴では同じ ID の記録を重複させない', () => {
  const board = message({ type: 'conversation_records', records: [record('t1', 'tool', '', 1), record('u1', 'user', '書いて', 1)] })
  const state = run(board, board)
  assert.deepEqual([...state.records.keys()], ['t1', 'u1'])
  assert.equal(state.utterance, undefined)
})

test('接続の出来事ごとに、消すものと残すものを分ける', () => {
  const talking = (): SessionState => run(
    { type: 'connecting' }, { type: 'open' }, { type: 'mic_ready' },
    message({ type: 'conversation_records', records: [record('t1', 'tool', '', 3), record('u1', 'user', '質問', 3)] }),
    userRecords(['質問', 3]), progress(3, '応答'),
  )
  const kept = (state: SessionState) => ({
    connection: state.connection, mic: state.mic, recognition: state.recognition, generation: state.generation,
    bubble: bubbleOf(state).visible, speaking: state.speaking, history: state.records.size,
  })
  assert.deepEqual(kept(talking()), { connection: 'online', mic: 'idle', recognition: 'done', generation: 3, bubble: true, speaking: true, history: 2 })
  // 接続を試み始めた: 世代・発話・再生中の区間を消し、会話履歴は残す。
  assert.deepEqual(kept(sessionReducer(talking(), { type: 'connecting' })), { connection: 'connecting', mic: 'idle', recognition: 'connecting', generation: 0, bubble: false, speaking: false, history: 2 })
  // マイクを取れなくても、他端末の音声会話の表示は続ける。
  assert.deepEqual(kept(sessionReducer(talking(), { type: 'mic_failed' })), { connection: 'online', mic: 'idle', recognition: 'stopped', generation: 3, bubble: true, speaking: true, history: 2 })
  // 再接続を待つ間にも、吹き出しは残さない。
  assert.deepEqual(kept(sessionReducer(talking(), { type: 'closed' })), { connection: 'offline', mic: 'idle', recognition: 'stopped', generation: 3, bubble: false, speaking: false, history: 2 })
  // 手動で切断した: 吹き出しと読み上げ中の印を消す。
  assert.deepEqual(kept(sessionReducer(talking(), { type: 'disconnected' })), { connection: 'offline', mic: 'idle', recognition: 'stopped', generation: 3, bubble: false, speaking: false, history: 2 })
})

test('音声の履歴を受け取り直しても吹き出しは更新しない', () => {
  const records = [record('1', 'user', '昔の発話'), record('2', 'tool', '結果')]
  const state = run(message({ type: 'conversation_records', records }))
  assert.equal(bubbleOf(state).visible, false)
  assert.equal(state.records.size, 2)
})

test('割り込みで世代が進んでも、次の文章が届くまで吹き出しを残す', () => {
  let state = run(userRecords(['前の質問', 1]), progress(1, '前の応答'))
  assert.equal(bubbleOf(state).visible, true)
  state = sessionReducer(state, message({ type: 'playback_stop', generation_id: 2 }))
  assert.deepEqual([bubbleOf(state).user, bubbleOf(state).assistant, bubbleOf(state).visible], ['前の質問', '前の応答', true])
  state = sessionReducer(state, userRecords(['割り込んだ質問', 2]))
  assert.equal(bubbleTimeoutMs(state), 30_000)
  assert.deepEqual([bubbleOf(state).user, bubbleOf(state).assistant], ['割り込んだ質問', '前の応答'])
  state = sessionReducer(state, progress(2, '新しい応答'))
  assert.deepEqual([bubbleOf(state).user, bubbleOf(state).assistant], ['割り込んだ質問', '新しい応答'])
})

test('判定前の世代で届く発話は、応答開始で世代が進んでも消さない', () => {
  // PR #491 以降、初回の発話は世代0で記録され、応答すると決まってから世代1になる。
  let state = run(message({ type: 'speech_start' }), message({ type: 'speech_end' }), userRecords(['今日の天気は？', 0]))
  const advance = (event: SessionEvent) => {
    state = sessionReducer(state, event)
    assert.equal(bubbleOf(state).user, '今日の天気は？')
    assert.equal(bubbleOf(state).visible, true)
  }
  advance(message({ type: 'playback_stop', generation_id: 1 }))
  advance(progress(1, '晴れです。'))
  advance(progress(1, undefined, true))
  assert.equal(bubbleOf(state).assistant, '晴れです。')
})

test('相槌で一時停止しても表示を残し、次の質問の応答へ空欄を挟まず切り替える', () => {
  let state = run(userRecords(['説明して', 0]), message({ type: 'playback_stop', generation_id: 1 }), progress(1, '説明の途中です。'))
  const advance = (event: SessionEvent, user: string, assistant: string) => {
    state = sessionReducer(state, event)
    assert.deepEqual([bubbleOf(state).user, bubbleOf(state).assistant, bubbleOf(state).visible], [user, assistant, true])
  }
  advance(message({ type: 'speech_start' }), '説明して', '説明の途中です。')
  advance(message({ type: 'speech_end' }), '説明して', '説明の途中です。')
  advance(userRecords(['うん', 1]), 'うん', '説明の途中です。')
  advance(progress(1, '説明の続きです。'), 'うん', '説明の続きです。')
  advance(userRecords(['もう少し詳しく', 1]), 'もう少し詳しく', '説明の続きです。')
  advance(message({ type: 'playback_stop', generation_id: 2 }), 'もう少し詳しく', '説明の続きです。')
  advance(progress(1, '遅れた古い音声'), 'もう少し詳しく', '説明の続きです。')
  advance(progress(1, undefined, true), 'もう少し詳しく', '説明の続きです。')
  advance(progress(2, '詳しい説明です。'), 'もう少し詳しく', '詳しい説明です。')
  advance(userRecords(['遅れた初回の文字起こし', 0]), 'もう少し詳しく', '詳しい説明です。')
})

test('世代が進んだ後に届く判定前の文字起こしも表示する', () => {
  const state = run(progress(2, '新しい応答'), userRecords(['直前の質問', 1]), userRecords(['遅れた古い質問', 0]))
  assert.deepEqual([bubbleOf(state).user, bubbleOf(state).assistant], ['直前の質問', '新しい応答'])
})

test('接続中の端末の一覧は届くたびに置き換え、接続が切れたら空にする', () => {
  const displays = [{ name: 'SE', active: true, self: true }, { name: '16e', active: false, self: false }]
  let state = run({ type: 'open' }, message({ type: 'displays', displays }))
  assert.deepEqual(state.displays, displays)
  state = sessionReducer(state, message({ type: 'displays', displays: 'broken' }))
  assert.deepEqual(state.displays, displays)
  assert.deepEqual(sessionReducer(state, { type: 'closed' }).displays, [])
  assert.deepEqual(sessionReducer(state, { type: 'disconnected' }).displays, [])
})

test('吹き出しの期限が来たら表示データを消し、履歴は残す', () => {
  let state = run(message({ type: 'conversation_records', records: [record('speech', 'user', '質問')] }), userRecords(['質問', 1]), progress(1, '返答'), progress(1, undefined, true))
  state = sessionReducer(state, expiry(state))
  assert.equal(bubbleOf(state).visible, false)
  assert.equal(state.speech, undefined)
  assert.equal(bubbleOf(state).user, '')
  assert.equal(state.records.size, 1)
  state = sessionReducer(state, progress(1, '続き'))
  assert.equal(bubbleOf(state).visible, true)
})

test('読み上げ中や新しい発話の返答待ちでは、古い期限通知で吹き出しを消さない', () => {
  let state = run(progress(1, '返答'))
  assert.equal(bubbleOf(sessionReducer(state, expiry(state))).visible, true)
  state = sessionReducer(state, progress(1, undefined, true))
  state = sessionReducer(state, message({ type: 'speech_start' }))
  assert.equal(bubbleOf(sessionReducer(state, expiry(state))).visible, true)
  state = sessionReducer(state, message({ type: 'speech_end' }))
  const oldExpiry = expiry(state)
  state = sessionReducer(state, userRecords(['次の質問', 2]))
  assert.equal(state.waitingForResponse, true)
  assert.equal(bubbleOf(sessionReducer(state, oldExpiry)).visible, true)
})

test('消した吹き出しは新しい発話で再表示し、遅れた古い発話では再表示しない', () => {
  let state = run(userRecords(['質問', 2]), progress(2, '返答'), progress(2, undefined, true))
  state = sessionReducer(state, expiry(state))
  state = sessionReducer(state, userRecords(['古い質問', 1]))
  assert.equal(bubbleOf(state).visible, false)
  state = sessionReducer(state, userRecords(['次の質問', 3]))
  assert.equal(bubbleOf(state).visible, true)
})

test('消した吹き出しは音声の検出・終了だけでは再表示しない', () => {
  let state = run(userRecords(['質問', 1]), progress(1, '前の返答'), progress(1, undefined, true))
  state = sessionReducer(state, expiry(state))
  for (const type of ['speech_start', 'speech_end']) {
    state = sessionReducer(state, message({ type }))
    assert.equal(bubbleOf(state).visible, false)
    assert.equal(state.waitingForResponse, false)
  }
  state = sessionReducer(state, userRecords(['次の質問', 2]))
  assert.equal(bubbleOf(state).visible, true)
  assert.equal(state.waitingForResponse, true)
})

test('文字起こしのない音声の検出後も、前の吹き出しを期限で消せる', () => {
  let state = run(progress(1, '前の返答'), progress(1, undefined, true), message({ type: 'speech_start' }))
  state = sessionReducer(state, expiry(state))
  assert.equal(bubbleOf(state).visible, true)
  state = sessionReducer(state, message({ type: 'speech_end' }))
  state = sessionReducer(state, expiry(state))
  assert.equal(bubbleOf(state).visible, false)
})

test('温度・湿度の記録だけでは消した吹き出しを再表示せず、新しい読み上げなら再表示する', () => {
  let state = run(progress(1, '前の返答'), progress(1, undefined, true))
  state = sessionReducer(state, expiry(state))
  for (const source of ['switchbot_temperature', 'switchbot_humidity']) {
    state = sessionReducer(state, message({ type: 'conversation_records', records: [{
      id: source, role: 'system', source, text: '値が変化しました', created_at: '2026-12-01T00:00:00Z',
    }] }))
    assert.equal(bubbleOf(state).visible, false)
    assert.equal(state.waitingForResponse, false)
    assert.ok(state.records.has(source))
  }
  state = sessionReducer(state, progress(2, '室温が変わりました'))
  assert.equal(bubbleOf(state).visible, true)
  assert.equal(bubbleOf(state).assistant, '室温が変わりました')
})

test('返答待ち中に音声の検出・終了が重なっても、確定した質問への返答待ちは維持する', () => {
  const state = run(userRecords(['質問', 1]), message({ type: 'speech_start' }), message({ type: 'speech_end' }))
  assert.equal(state.waitingForResponse, true)
  assert.equal(bubbleOf(state).visible, true)
})

test('既知の発話や通知も全履歴に保持し、吹き出しには追加しない', () => {
  const before = run(userRecords(['質問', 2]), progress(2, '返答'))
  const records = [
    { ...record('agent', 'agent', '返答', 2), user_already_knows: true },
    { ...record('quiet-user', 'user', '', 2), user_already_knows: true },
    { ...record('notice', 'system', '音声が遮られた', 2), user_already_knows: true },
  ]
  const next = sessionReducer(before, message({ type: 'conversation_records', records }))
  assert.equal(next.records.size, 3)
  assert.deepEqual(bubbleOf(next), bubbleOf(before))
  assert.equal(next.waitingForResponse, before.waitingForResponse)
})

test('APIエラーでは応答待ちを終え、再接続成功で認識状態を戻す', () => {
  let state = { ...initialSessionState(), speaking: true, waitingForResponse: true }
  state = sessionReducer(state, message({ type: 'realtime_status', status: 'error' }))
  assert.equal(state.recognition, 'error')
  assert.equal(state.speaking, false)
  assert.equal(state.waitingForResponse, false)
  state = sessionReducer(state, message({ type: 'realtime_status', status: 'connected' }))
  assert.equal(state.recognition, 'idle')
})


test('テキスト投稿と画像を履歴に残し、吹き出しは変えない', () => {
  for (const source of ['text_input', 'http', '別の入力元']) {
    for (const text of ['投稿の本文', '']) {
      const before = run(userRecords(['音声の質問', 3]))
      const post = { ...record(`post-${source}-${text}`, 'user_post', text), source }
      const photo: ConversationRecord = {
        ...record('image', 'user_post', ''), user_already_knows: true,
        record: { kind: 'media', mediaId: 'photo', mediaType: 'image/png', sizeBytes: 100 },
      }
      const next = sessionReducer(before, message({ type: 'conversation_records', records: [photo, post] }))
      assert.deepEqual(next.records.get('image'), photo)
      assert.deepEqual(bubbleOf(next), bubbleOf(before))
      assert.equal(next.waitingForResponse, before.waitingForResponse)
      const entries = historyEntries(next.records.values())
      assert.equal(entries.length, 2)
      assert.equal(entries[1].kind, 'inbound')
      if (entries[1].kind === 'inbound') {
        assert.equal(entries[1].text, text)
      }
    }
  }
})

test('応答が来ない発話だけの吹き出しにも期限があり、次の発話を空から表示する', () => {
  let state = run(userRecords(['無回答の発話', 0]))
  assert.equal(bubbleTimeoutMs(state), 30_000)
  state = sessionReducer(state, expiry(state))
  assert.equal(bubbleOf(state).visible, false)
  assert.equal(state.waitingForResponse, false)
  state = sessionReducer(state, userRecords(['新しい発話', 0]))
  assert.deepEqual(bubbleOf(state), { user: '新しい発話', assistant: '', speech: undefined, visible: true })
})

test('吹き出しが消えたあとに既出または一世代前の書き起こしが遅れても再表示しない', () => {
  const before = userRecords(['前の質問', 0])
  let state = run(before, progress(1, '前の回答'), progress(1, undefined, true))
  state = sessionReducer(state, expiry(state))
  for (const event of [before, userRecords(['遅い前の質問', 0]), userRecords(['   ', 1])]) {
    state = sessionReducer(state, event)
    assert.equal(bubbleOf(state).visible, false)
  }
  state = sessionReducer(state, userRecords(['次の質問', 1]))
  assert.deepEqual(bubbleOf(state), { user: '次の質問', assistant: '', speech: undefined, visible: true })
})

test('相槌で同じ読み上げ区間が一時停止したときは、終了通知まで期限を開始しない', () => {
  let state = run(progress(2, '長い読み上げ'), message({ type: 'speech_start' }), message({ type: 'speech_end' }), userRecords(['うん', 2]))
  assert.equal(bubbleTimeoutMs(state), undefined)
  state = sessionReducer(state, progress(2, undefined, true))
  assert.equal(bubbleTimeoutMs(state), 3_000)
})

test('認識の再接続や音声担当の切断で終了通知が来なくても表示が残り続けない', () => {
  const playback = run(progress(1, '読み上げ中'), message({ type: 'speech_start' }))
  for (const status of ['connecting', 'error']) {
    const interrupted = sessionReducer(playback, message({ type: 'realtime_status', status }))
    assert.equal(bubbleTimeoutMs(interrupted), 3_000)
    assert.equal(bubbleOf(sessionReducer(interrupted, expiry(interrupted))).visible, false)
  }
  const state = run(progress(1, '読み上げ中'), message({ type: 'displays', displays: [{ name: 'iPhone', active: true, self: false }] }))
  const disconnected = sessionReducer(state, message({ type: 'displays', displays: [] }))
  assert.equal(bubbleOf(disconnected).visible, false)
})

test('本文のない再生通知だけでは再生中にならず、AIの本文はユーザー欄に入らない', () => {
  const state = run(progress(1, undefined), progress(1, 'AIの発話'), message({ type: 'conversation_records', records: [record('assistant', 'agent', 'AIの発話', 1)] }))
  assert.equal(bubbleOf(state).user, '')
  assert.equal(bubbleOf(state).assistant, 'AIの発話')
  assert.equal(run(progress(1, undefined)).speaking, false)
})

test('発話検知の待機をサーバーから受け取り、接続エラーと再接続では消す', () => {
  let state = sessionReducer(initialSessionState(), { type: 'open' })
  state = sessionReducer(state, message({ type: 'speech_start' }))
  assert.equal(state.mic, 'detecting')
  state = sessionReducer(state, message({ type: 'vad_waiting', waiting: true }))
  assert.equal(state.vadWaiting, true)
  assert.equal(state.mic, 'idle')
  assert.equal(state.recognition, 'idle')
  assert.equal(sessionReducer(state, message({ type: 'vad_waiting', waiting: false })).vadWaiting, false)
  assert.equal(sessionReducer(state, message({ type: 'realtime_status', status: 'error' })).vadWaiting, false)
  assert.equal(sessionReducer(state, { type: 'closed' }).vadWaiting, false)
  assert.equal(sessionReducer(state, { type: 'connecting' }).vadWaiting, false)
})

test('次の会話が始まっても受信済みの通知とツールのライブ表示は維持する', () => {
  const state = run(message({ type: 'conversation_records', current_conversation_start_id: 'first', records: [
    record('first','user','前の会話',1),
    { ...record('temporary','background','いまだけ',1) },
    { ...record('board','tool','ホワイトボードに表示する本文',1), source: 'set_whiteboard', retain_title_only: true },
    record('ordinary','tool','残す結果',1),
  ] }))
  const next = sessionReducer(state, message({ type: 'conversation_records', current_conversation_start_id: 'next', records: [
    record('next','user','今回の会話',2),
    { ...record('current-tool','tool','まだ表示する',2) },
  ] }))
  assert.deepEqual([...next.records.keys()], ['first', 'temporary', 'board', 'ordinary', 'next', 'current-tool'])
  assert.equal(next.records.get('board')?.text, state.records.get('board')?.text)
  assert.equal(next.currentConversationStartId, 'next')
})

test('頭脳AIの処理状態は音声接続・吹き出しの期限に依存せず、再接続時に受け直す', () => {
  let state = sessionReducer(initialSessionState(), { type: 'connecting', audioSource: 'disabled' })
  state = sessionReducer(state, { type: 'open' })
  state = sessionReducer(state, { type: 'message', message: { type: 'brain_activity', processing: true } })
  assert.equal(state.brainProcessing, true)
  state = sessionReducer(state, { type: 'message', message: { type: 'playback_progress', generation_id: 1, end: true } })
  assert.equal(state.brainProcessing, true)
  state = sessionReducer(state, { type: 'message', message: { type: 'brain_activity', processing: false } })
  assert.equal(state.brainProcessing, false)
  state = sessionReducer(state, { type: 'message', message: { type: 'brain_activity', processing: true } })
  state = sessionReducer(state, { type: 'closed' })
  assert.equal(state.brainProcessing, false)
  state = sessionReducer(state, { type: 'connecting', audioSource: 'disabled' })
  state = sessionReducer(state, { type: 'open' })
  state = sessionReducer(state, { type: 'message', message: { type: 'brain_activity', processing: true } })
  assert.equal(state.brainProcessing, true)
})
