import test from 'node:test'
import assert from 'node:assert/strict'
import { bindChatViewport } from './chatViewport.ts'

function setup() {
  const viewport = Object.assign(new EventTarget(), { scale: 1, height: 844, offsetTop: 0 })
  const layout = new EventTarget()
  const styles = new Map<string, string>()
  const style = {
    setProperty: (name: string, value: string) => { styles.set(name, value) },
    removeProperty: (name: string) => { const value = styles.get(name) ?? ''; styles.delete(name); return value },
  }
  const stop = bindChatViewport(style, viewport, layout as unknown as Window)
  return { viewport, layout, styles, stop }
}

test('キーボードで可視領域が縮みかつ下に移動しても、上端と高さを同期する', () => {
  const { viewport, styles, stop } = setup()
  assert.equal(styles.get('--chat-visible-height'), '844px')
  assert.equal(styles.get('--chat-visible-top'), '0px')
  viewport.height = 320
  viewport.offsetTop = 445
  viewport.dispatchEvent(new Event('resize'))
  assert.equal(styles.get('--chat-visible-height'), '320px')
  assert.equal(styles.get('--chat-visible-top'), '445px')
  viewport.offsetTop = 400
  viewport.dispatchEvent(new Event('scroll'))
  assert.equal(styles.get('--chat-visible-height'), '320px')
  assert.equal(styles.get('--chat-visible-top'), '400px')
  viewport.height = 844
  viewport.offsetTop = 0
  viewport.dispatchEvent(new Event('resize'))
  assert.equal(styles.get('--chat-visible-height'), '844px')
  assert.equal(styles.get('--chat-visible-top'), '0px')
  stop()
  viewport.height = 300
  viewport.dispatchEvent(new Event('resize'))
  assert.equal(styles.size, 0)
})

test('ズーム時・一時的な高さ0・viewportなしでは既定のCSSに戻し、復帰後に再同期する', () => {
  const { viewport, layout, styles, stop } = setup()
  viewport.scale = 1.5
  viewport.dispatchEvent(new Event('resize'))
  assert.equal(styles.size, 0)
  viewport.scale = 1
  viewport.height = 0
  layout.dispatchEvent(new Event('resize'))
  assert.equal(styles.size, 0)
  viewport.height = 600
  viewport.offsetTop = 100
  layout.dispatchEvent(new Event('scroll'))
  assert.equal(styles.get('--chat-visible-height'), '600px')
  assert.equal(styles.get('--chat-visible-top'), '100px')
  stop()
})
