import test from 'node:test'
import assert from 'node:assert/strict'
import { extensionOwnsPresentation } from './extensionPresentationState.ts'

test('拡張が全画面表示を確定し、生存している間だけWebの画面を停止する', () => {
  const owned = {speakerProtocol:'1',speakerUi:'owned',speakerVoiceUntil:'8000'}
  assert.equal(extensionOwnsPresentation(owned, 1000, false), true)
  assert.equal(extensionOwnsPresentation(owned, 8001, false), false)
  assert.equal(extensionOwnsPresentation(owned, 8001, true), true)
  assert.equal(extensionOwnsPresentation({...owned,speakerUi:undefined},1000,false),false)
  assert.equal(extensionOwnsPresentation({...owned,speakerProtocol:'0'},1000,false),false)
  assert.equal(extensionOwnsPresentation(undefined,1000,false),false)
})
