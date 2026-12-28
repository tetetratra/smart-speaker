// 最新ボードの先頭への自動移動と、利用者が過去のボードを読むための移動を区別する。
export type BoardScrollState = {
  following: boolean
  behavior: ScrollBehavior
  target?: number
}

export function boardScrollPosition(state: BoardScrollState, position: number, latest: number): BoardScrollState {
  if (Math.abs(position - latest) <= 32) return { following: true, behavior: 'auto', target: latest }
  // smooth の途中は scroll イベントが何度も届く。画像などで最新位置が変わった場合も
  // 以前の位置を手動スクロールと誤認せず、ResizeObserver に追従を任せる。
  if (state.following && (state.behavior === 'smooth' || state.target !== latest)) return state
  return { following: false, behavior: 'auto', target: latest }
}
