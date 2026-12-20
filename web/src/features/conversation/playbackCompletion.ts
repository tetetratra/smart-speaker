// RTPの位置が受信トラックの再生側に現れたあと、Web Audioがその時点より後を出力するまで待つ。
// 送信終了だけでは判断せず、受信側で観測できない端末では確認を送らない。
export function observePlaybackEnd(options: {
  trackReceived(): boolean
  clock(): { current: number; rendered: number } | undefined
  acknowledge(): void
}): () => void {
  const started = performance.now()
  let target: number | undefined
  let timer: ReturnType<typeof setTimeout>
  const check = () => {
    if (performance.now() - started > 9_000) return
    const clock = options.clock()
    if (clock) {
      if (target === undefined && options.trackReceived()) {
        // 最後のOpusフレームは20ms。Web Audioの出力済み位置が、このフレームの分も進むのを待つ。
        target = clock.current + 0.020
      }
      if (target !== undefined && clock.rendered >= target) {
        options.acknowledge()
        return
      }
    } else {
      target = undefined
    }
    timer = setTimeout(check, 25)
  }
  check()
  return () => clearTimeout(timer)
}
