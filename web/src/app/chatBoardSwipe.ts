// 上下スクロールとは区別し、横方向に十分動いたときだけ開閉する。
export function boardSwipeTarget(dx: number, dy: number): boolean | undefined {
  if (Math.abs(dx) < 40 || Math.abs(dx) < Math.abs(dy) * 1.5) return undefined
  return dx > 0
}
