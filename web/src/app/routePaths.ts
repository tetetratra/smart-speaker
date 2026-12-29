// Screen は画面の種類。live は音声会話をするアプリ画面。
export type Screen = 'live' | 'chat' | 'memory' | 'globalstate' | 'schedules' | 'actions' | 'settings' | 'history' | 'usage' | 'shell'

// 画面を足すときは、ここにパスを追加する。
const routes: Record<Screen, string> = {
  live: '/app',
  chat: '/chat',
  memory: '/memory',
  globalstate: '/global-states',
  actions: '/actions',
  schedules: '/schedules',
  settings: '/settings',
  usage: '/usage',
  history: '/history',
  shell: '/shell',
}

// 画面はパスだけで決める。/ と未知のパスはメイン画面として扱う。
export function screenFromLocation(pathname: string): Screen {
  const path = pathname.replace(/\/+$/, '')
  return (Object.keys(routes) as Screen[]).find(screen => routes[screen] === path) ?? 'live'
}

// 画面URLを作る。画面指定に使っていたuiを除き、絞り込みなどのクエリは残す。
export function screenURL(screen: Screen, search: string): string {
  const params = new URLSearchParams(search)
  params.delete('ui')
  const nextQuery = params.toString()
  return nextQuery ? `${routes[screen]}?${nextQuery}` : routes[screen]
}
