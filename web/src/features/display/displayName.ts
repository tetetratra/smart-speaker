// この端末の名前（端末の一覧や、AI に端末を切り替えてもらうときに使う）を cookie に保存する。
// cookie は /ws/chat の接続時にサーバーへ送られ、サーバーはこの名前で端末を一覧に載せる。保存していなければ User-Agent から名前を作る。

const cookieName = 'display_name'
// Chrome は cookie の期限を400日までに縮める。Safari は JavaScript で書いた cookie の期限を7日に縮めるので、接続のたびに書き直す。
const maxAgeSeconds = 400 * 24 * 60 * 60

// parseDisplayName は cookie の文字列から、保存した名前を取り出す。なければ空文字を返す。
export function parseDisplayName(cookie: string): string {
  for (const entry of cookie.split(';')) {
    const [key, ...value] = entry.trim().split('=')
    if (key !== cookieName) continue
    try {
      return decodeURIComponent(value.join('='))
    } catch {
      return ''
    }
  }
  return ''
}

// displayNameCookie は、名前を保存する cookie の文字列を作る。空の名前は cookie を消す。
export function displayNameCookie(name: string): string {
  const trimmed = name.trim()
  const maxAge = trimmed ? maxAgeSeconds : 0
  return `${cookieName}=${encodeURIComponent(trimmed)}; path=/; max-age=${maxAge}; SameSite=Lax`
}

export function readDisplayName(): string {
  return parseDisplayName(document.cookie)
}

export function saveDisplayName(name: string) {
  document.cookie = displayNameCookie(name)
}

// refreshDisplayNameCookie は、保存した名前の cookie を書き直して期限を延ばす。接続を試みるたびに呼ぶ。
export function refreshDisplayNameCookie() {
  const name = readDisplayName()
  if (name) saveDisplayName(name)
}

// 接続セッションをブラウザプロファイル単位でまとめるための識別子。
export function refreshDeviceKeyCookie() {
  const key = document.cookie.split(';').map(part => part.trim()).find(part => part.startsWith('device_key='))?.slice(11)
  const value = key || (typeof crypto.randomUUID === 'function' ? crypto.randomUUID() : 'xxxxxxxx-xxxx-4xxx-yxxx-xxxxxxxxxxxx'.replace(/[xy]/g, c => (crypto.getRandomValues(new Uint8Array(1))[0] & (c === 'x' ? 15 : 3) | (c === 'y' ? 8 : 0)).toString(16)))
  document.cookie = `device_key=${value}; path=/; max-age=${maxAgeSeconds}; SameSite=Lax`
}
