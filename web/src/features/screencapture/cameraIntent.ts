// 明示的なカメラ共有の意思は、再読み込みされる同じタブだけに残す。
// opener のある新規タブでは sessionStorage が複製され得るため、タブ名の印でも照合する。
const key = 'smart-speaker-camera-enabled'
const tabPrefix = 'smart-speaker-camera:'

function storage(): Storage | undefined {
  try { return window.sessionStorage } catch { return undefined }
}

export function saveCameraIntent(enabled: boolean) {
  try {
    if (enabled) {
      // アプリ以外が付けたタブ名には触らない。固有の印を保存できなければ復帰しない。
      if (window.name && !window.name.startsWith(tabPrefix)) return
      if (!window.name) window.name = tabPrefix + crypto.randomUUID()
      storage()?.setItem(key, window.name)
    } else {
      storage()?.removeItem(key)
      if (window.name?.startsWith(tabPrefix)) window.name = ''
    }
  } catch { /* 保存できないブラウザでは自動復帰しない。 */ }
}

export function readCameraReloadIntent(navigationType = (performance.getEntriesByType('navigation')[0] as PerformanceNavigationTiming | undefined)?.type) {
  if (navigationType !== 'reload') {
    saveCameraIntent(false)
    return false
  }
  try {
    if (window.name?.startsWith(tabPrefix) && storage()?.getItem(key) === window.name) return true
  } catch { /* 保存値を確認できない場合も復帰しない。 */ }
  saveCameraIntent(false)
  return false
}

// 自動復帰はブラウザの権限を既に得ている場合に限る。非対応・一時許可の失効等は本人の操作に任せる。
export async function cameraPermission(): Promise<PermissionStatus | undefined> {
  try {
    return await navigator.permissions?.query({ name: 'camera' as PermissionName })
  } catch { return undefined }
}
