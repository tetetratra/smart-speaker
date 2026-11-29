import { requestJSON } from '../../shared/backend'

// requireWake は、まどろみモードを有効にする。
export async function requireWake(): Promise<void> {
  await requestJSON('/api/wake-mode', 'まどろみモードにできませんでした', { method: 'PUT', body: { required: true } })
}

// wake は、通常どおり会話できる半覚醒状態にする。
export async function wake(): Promise<void> {
  await requestJSON('/api/wake-mode/wake', '半覚醒にできませんでした', { method: 'POST' })
}
