import { useEffect, useLayoutEffect, useState } from 'react'
import { extensionPanelID } from '../features/conversation/extensionAudio'

import { extensionOwnsPresentation } from './extensionPresentationState'
import type { MicStatus, RecognitionStatus } from '../features/conversation/sessionReducer'
import type { settingsMode } from '../features/conversation/settingsMode'
import type { CaptureStatus } from '../features/screencapture/capture'

export type ExtensionFrame = { deviceKey: string; parentOrigin: string; mode?: ReturnType<typeof settingsMode>; mic?: MicStatus; recognition?: RecognitionStatus; cameraStatus?: CaptureStatus }

// 拡張が作るフレームの親はchrome-extensionオリジン。通常ページのクエリから権限や操作を決めない。
export function extensionParentOrigin(): string | undefined {
  if (window.parent === window) return
  const origin = window.location.ancestorOrigins?.[0]
  if (origin && /^chrome-extension:\/\/[a-p]{32}$/.test(origin)) return origin
}

export function useExtensionFrame(parentOrigin?: string) {
  const [frame, setFrame] = useState<ExtensionFrame>()
  useEffect(() => {
    if (!parentOrigin) return
    const receive = (event: MessageEvent) => {
      if (event.source !== window.parent || event.origin !== parentOrigin || event.data?.type !== 'speaker:frame-config') return
      const {deviceKey, mode, mic, recognition, cameraStatus} = event.data
      if (typeof deviceKey === 'string' && deviceKey) setFrame(previous => {
        const next = { deviceKey, parentOrigin,
          mode: ['off','inactive','normal','vad-waiting','awake','dozing'].includes(mode) ? mode : undefined,
          mic: ['idle','detecting'].includes(mic) ? mic : undefined,
          recognition: ['stopped','connecting','idle','recognizing','finalizing','done','error'].includes(recognition) ? recognition : undefined,
          cameraStatus: ['off','on','starting','error','unsupported'].includes(cameraStatus) ? cameraStatus : undefined
        }
        return previous && Object.keys(next).every(key => next[key as keyof ExtensionFrame] === previous[key as keyof ExtensionFrame]) ? previous : next
      })
    }
    window.addEventListener('message', receive)
    window.parent.postMessage({ type: 'speaker:frame-ready' }, parentOrigin)
    return () => window.removeEventListener('message', receive)
  }, [parentOrigin])
  return frame
}

export function frameAction(frame: ExtensionFrame, action: 'home' | 'browser' | 'options' | 'ready') {
  window.parent.postMessage({ type: 'speaker:frame-action', action }, frame.parentOrigin)
}

function ownsPage() {
  return extensionOwnsPresentation(document.getElementById(extensionPanelID)?.dataset, Date.now(), document.hidden)
}

// 拡張が表示を引き継いだらWebアプリのコンポーネントと接続ごと終了する。
export function useExtensionPresentation() {
  const [owned, setOwned] = useState(ownsPage)
  useLayoutEffect(() => {
    if (extensionParentOrigin()) return
    document.documentElement.dataset.speakerWebOwner = String(!owned)
    return () => { delete document.documentElement.dataset.speakerWebOwner }
  }, [owned])
  useEffect(() => {
    const root = document.documentElement
    let timer: number | undefined
    const update = () => {
      window.clearTimeout(timer)
      const host = document.getElementById(extensionPanelID)
      const now = Date.now()
      setOwned(extensionOwnsPresentation(host?.dataset, now, document.hidden))
      const until = Number(host?.dataset.speakerVoiceUntil)
      if (until > now) timer = window.setTimeout(update, until - now + 1)
    }
    const hostObserver = new MutationObserver(update)
    const sync = () => {
      hostObserver.disconnect()
      const host = document.getElementById(extensionPanelID)
      if (host) hostObserver.observe(host, {attributes: true, attributeFilter: ['data-speaker-ui','data-speaker-voice-until','data-speaker-protocol']})
      update()
    }
    const rootObserver = new MutationObserver(sync)
    rootObserver.observe(root, {childList: true})
    document.addEventListener('visibilitychange', update)
    sync()
    return () => { rootObserver.disconnect(); hostObserver.disconnect(); window.clearTimeout(timer); document.removeEventListener('visibilitychange',update) }
  }, [])
  return owned
}
