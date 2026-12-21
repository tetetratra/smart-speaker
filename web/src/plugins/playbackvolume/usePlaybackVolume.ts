import { useCallback, useEffect, useState } from 'react'
import type { ScreenConnection } from '../../shared/useMessageListeners'

// サーバーの internal/plugins/playbackvolume と同じ段階・同じ既定値にする。
export const playbackVolumeLevels = ['mute', 'quiet', 'low', 'normal', 'boost'] as const
export type PlaybackVolumeLevel = typeof playbackVolumeLevels[number]
export const defaultPlaybackVolumeLevel: PlaybackVolumeLevel = 'low'

// 段階ごとに音声へ掛ける倍率。
export const playbackVolumeGains: Record<PlaybackVolumeLevel, number> = {
  mute: 0,
  quiet: 0.3,
  low: 0.6,
  normal: 1.0,
  boost: 1.5,
}

function isPlaybackVolumeLevel(value: unknown): value is PlaybackVolumeLevel {
  return playbackVolumeLevels.includes(value as PlaybackVolumeLevel)
}

// 再生音量は全端末で共通の値をサーバーが持ち、会話 WebSocket から接続時と変更時に届く。
// 切断中の変更はこの画面だけに効き、再接続でサーバーの値に戻る。
export function usePlaybackVolume({ listen, send }: ScreenConnection): [PlaybackVolumeLevel, (level: PlaybackVolumeLevel) => void] {
  const [level, setLevel] = useState<PlaybackVolumeLevel>(defaultPlaybackVolumeLevel)
  useEffect(() => listen('playback_volume', ({ level: next }) => {
    if (isPlaybackVolumeLevel(next)) setLevel(next)
  }), [listen])

  const change = useCallback((next: PlaybackVolumeLevel) => {
    setLevel(next)
    send({ type: 'set_playback_volume', level: next })
  }, [send])

  return [level, change]
}
