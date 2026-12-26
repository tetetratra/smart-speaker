import { useEffect, useLayoutEffect, useRef } from 'react'
import type { Screen } from './routes'
import { atTextEdge, directionalIndex, keepsArrowKey, type Direction } from './remoteNavigation'

const focusable = 'button, input, select, textarea, a[href], summary, [tabindex], [contenteditable="true"]'
const directions = new Set(['ArrowUp', 'ArrowDown', 'ArrowLeft', 'ArrowRight'])

function candidates(root: HTMLElement): HTMLElement[] {
  return [...root.querySelectorAll<HTMLElement>(focusable)].filter(element =>
    element.tabIndex >= 0 && !element.matches(':disabled, [aria-disabled="true"]')
    && !element.closest('[hidden], [inert], [aria-hidden="true"]')
    && element.getClientRects().length > 0 && getComputedStyle(element).visibility !== 'hidden')
}

function focus(element: HTMLElement | undefined) {
  element?.focus({ preventScroll: true })
  element?.scrollIntoView({ block: 'nearest', inline: 'nearest' })
}

function defaultTarget(elements: HTMLElement[]) {
  return elements.find(element => element.hasAttribute('data-remote-default'))
    ?? elements.find(element => element.tagName === 'BUTTON') ?? elements[0]
}

// 画面の操作だけを受け持つ。方向キーを使ったときに有効にし、マウス・タッチ入力では解除する。
export function useRemoteNavigation(screen: Screen, goLive: () => void) {
  const remote = useRef(false)
  const liveFocus = useRef<HTMLElement>()

  useLayoutEffect(() => {
    if (!remote.current) return
    const root = document.getElementById('root')
    if (!root) return
    const elements = candidates(root)
    focus((screen === 'live' || screen === 'legacy') && liveFocus.current && elements.includes(liveFocus.current)
      ? liveFocus.current : defaultTarget(elements))
  }, [screen])

  useEffect(() => {
    const root = document.getElementById('root')
    if (!root) return
    const onPointer = () => {
      remote.current = false
      document.documentElement.classList.remove('remote-navigation')
    }
    const onFocus = (event: FocusEvent) => {
      if ((screen === 'live' || screen === 'legacy') && event.target instanceof HTMLElement && event.target.closest('[data-app-screen]')) liveFocus.current = event.target
    }
    const onKey = (event: KeyboardEvent) => {
      if (event.defaultPrevented || event.isComposing || event.keyCode === 229
        || event.altKey || event.ctrlKey || event.metaKey) return
      const active = document.activeElement instanceof HTMLElement ? document.activeElement : undefined
      const dialog = root.querySelector<HTMLDialogElement>('dialog[open]')
      const scope = dialog ?? root
      const elements = candidates(scope)
      const back = ['Escape', 'BrowserBack', 'GoBack'].includes(event.key)
      if (back) {
        // 入力中の戻るは編集を抜ける。モーダル内でも実行・キャンセルのボタンへ移れるようにする。
        if (remote.current && active?.matches('input, textarea, select, [contenteditable="true"]')) {
          event.preventDefault()
          const others = elements.filter(element => element !== active && !element.contains(active) && !active.contains(element))
          const index = directionalIndex(active.getBoundingClientRect(), others.map(element => element.getBoundingClientRect()), 'ArrowDown')
          focus(others[index] ?? defaultTarget(others))
          return
        }
        // Escapeのcancelはブラウザが発行する。別名の戻るキーも同じonCancelを経由し、実行中の閉鎖を防ぐ。
        if (dialog) {
          if (event.key !== 'Escape') {
            event.preventDefault()
            if (dialog.dispatchEvent(new Event('cancel', { cancelable: true }))) dialog.close()
          }
          return
        }
        if (!remote.current) return
        const scrollParent = active?.parentElement?.closest<HTMLElement>('[data-remote-scroll]')
        if (scrollParent && elements.includes(scrollParent)) {
          event.preventDefault()
          focus(scrollParent)
        } else if (screen !== 'live') {
          event.preventDefault()
          goLive()
        }
        return
      }
      if (event.key === 'Enter' && remote.current && active && scope.contains(active)) {
        if (event.repeat && !active.matches('input, textarea, [contenteditable="true"]')) event.preventDefault()
        else if (active.matches('input[type="checkbox"], input[type="radio"]')) {
          event.preventDefault()
          if (!event.repeat) active.click()
        } else if (active.hasAttribute('data-remote-scroll')) {
          event.preventDefault()
          focus(candidates(active)[0])
        }
        return
      }
      if (!directions.has(event.key) || event.shiftKey) return
      const direction = event.key as Direction
      if (active && elements.includes(active)) {
        const inputType = active instanceof HTMLInputElement ? active.type : ''
        const leavingText = active instanceof HTMLInputElement
          && atTextEdge(direction, active.selectionStart, active.selectionEnd, active.value.length)
        if (!leavingText && keepsArrowKey(active.tagName, inputType, active.isContentEditable, direction)) return
      }
      remote.current = true
      document.documentElement.classList.add('remote-navigation')
      if (!active || !elements.includes(active)) {
        event.preventDefault()
        focus(defaultTarget(elements))
        return
      }
      event.preventDefault()
      if (active.hasAttribute('data-remote-scroll') && (direction === 'ArrowDown' || direction === 'ArrowUp')) {
        const distance = Math.max(24, active.clientHeight * 0.7)
        const canScroll = direction === 'ArrowDown'
          ? active.scrollTop + active.clientHeight < active.scrollHeight - 1 : active.scrollTop > 1
        if (canScroll) {
          active.scrollBy(0, direction === 'ArrowDown' ? distance : -distance)
          return
        }
      }
      const others = elements.filter(element => element !== active && !element.contains(active) && !active.contains(element))
      const index = directionalIndex(active.getBoundingClientRect(), others.map(element => element.getBoundingClientRect()), direction)
      focus(others[index])
    }
    document.addEventListener('keydown', onKey)
    document.addEventListener('pointerdown', onPointer)
    document.addEventListener('focusin', onFocus)
    return () => {
      document.removeEventListener('keydown', onKey)
      document.removeEventListener('pointerdown', onPointer)
      document.removeEventListener('focusin', onFocus)
    }
  }, [screen, goLive])
}
