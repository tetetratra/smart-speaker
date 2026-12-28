// 端末（ブラウザプロファイル）ごとの追加回転。ブラウザが映像に適用する向きとは別に、利用者が補正する。
export const captureRotations = [0, 90, 180, 270] as const
export type CaptureRotation = typeof captureRotations[number]

export function captureRotation(value: unknown): CaptureRotation {
  return captureRotations.find(angle => angle === value) ?? 0
}

const key = 'smart-speaker.cameraRotation'
let currentRotation: CaptureRotation = 0
export function readCameraRotation(): CaptureRotation {
  try {
    const value = localStorage.getItem(key)
    if (value !== null) return captureRotation(Number(value))
  } catch { /* 保存領域を使えない場合も現在のタブでは設定を使える。 */ }
  return currentRotation
}
export function saveCameraRotation(rotation: CaptureRotation) {
  currentRotation = rotation
  try { localStorage.setItem(key, String(rotation)) } catch { /* 現在のタブに保持する。 */ }
}

// 描画時にブラウザが扱うフレームの表示サイズを基準とし、指定された角度だけ時計回りに追加回転する。
export function captureFrameGeometry(displayWidth: number, displayHeight: number, rotation: CaptureRotation) {
  const scale = Math.min(1, 1920 / Math.max(displayWidth, displayHeight))
  const width = Math.round(displayWidth * scale)
  const height = Math.round(displayHeight * scale)
  const swap = rotation === 90 || rotation === 270
  return { width, height, canvasWidth: swap ? height : width, canvasHeight: swap ? width : height }
}

export function drawCaptureFrame(frame: VideoFrame, rotation: CaptureRotation) {
  const { width, height, canvasWidth, canvasHeight } = captureFrameGeometry(frame.displayWidth, frame.displayHeight, rotation)
  const canvas = new OffscreenCanvas(canvasWidth, canvasHeight)
  const context = canvas.getContext('2d')
  if (!context || !canvas.width || !canvas.height) throw new Error('invalid frame')
  context.translate(canvasWidth / 2, canvasHeight / 2)
  context.rotate(rotation * Math.PI / 180)
  context.drawImage(frame, -width / 2, -height / 2, width, height)
  return canvas
}
