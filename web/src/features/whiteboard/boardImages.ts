// 画像APIの正規のUUIDパスだけを、隔離HTMLの親画面から取得できる参照として扱う。
export function isConversationImagePath(value: unknown): value is string {
  return typeof value === 'string' && value.trim() === value && /^\/api\/conversation\/images\/[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/.test(value)
}

export const isImageDataURL = (value: string) => /^data:image\/(?:png|jpeg|gif|webp);base64,/i.test(value)

// APIはJPEG・PNG・WebPを返す。404・異なる形式・リダイレクトは描画しない。
// HTML側にネットワーク権限を与えず、取得したデータURLだけを渡す。
export async function loadConversationImage(path: string, resolve: (path: string) => string, signal: AbortSignal,
  request: typeof fetch = fetch, toDataURL: (blob: Blob) => Promise<string> = blobToDataURL): Promise<string | undefined> {
  if (!isConversationImagePath(path)) return undefined
  try {
    const response = await request(resolve(path), { method: 'GET', signal, cache: 'no-store', redirect: 'error' })
    if (!response.ok) return undefined
    const blob = await response.blob()
    if (!['image/jpeg', 'image/png', 'image/webp'].includes(blob.type) || blob.size === 0 || blob.size > 20 * 1024 * 1024) return undefined
    const src = await toDataURL(blob)
    if (!isImageDataURL(src) || signal.aborted) return undefined
    return src
  } catch {
    return undefined
  }
}

function blobToDataURL(blob: Blob): Promise<string> {
  return new Promise((resolve, reject) => {
    const reader = new FileReader()
    reader.onload = () => typeof reader.result === 'string' ? resolve(reader.result) : reject(new Error('画像の変換に失敗しました'))
    reader.onerror = () => reject(reader.error)
    reader.readAsDataURL(blob)
  })
}
