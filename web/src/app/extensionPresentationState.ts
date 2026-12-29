import { extensionPanelProtocol } from '../features/conversation/extensionAudio.ts'

export function extensionOwnsPresentation(dataset: DOMStringMap | undefined, now: number, hidden: boolean) {
  if (dataset?.speakerProtocol !== extensionPanelProtocol || dataset.speakerUi !== 'owned') return false
  const until = Number(dataset.speakerVoiceUntil)
  return hidden || Number.isFinite(until) && until > now
}
