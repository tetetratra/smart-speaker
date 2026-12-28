export async function encodeCaptureJPEG(frame: VideoFrame | ImageBitmap): Promise<string> {
  // VideoFrameは表示寸法、ImageBitmapはブラウザが方向を反映した画像寸法を使う。
  const width = 'displayWidth' in frame ? frame.displayWidth : frame.width
  const height = 'displayHeight' in frame ? frame.displayHeight : frame.height
  const scale = Math.min(1, 1920 / Math.max(width, height))
  const canvas = new OffscreenCanvas(Math.round(width * scale), Math.round(height * scale))
  const context = canvas.getContext('2d')
  if (!context || !canvas.width || !canvas.height) throw new Error('invalid frame')
  context.drawImage(frame, 0, 0, canvas.width, canvas.height)
  const blob = await canvas.convertToBlob({ type: 'image/jpeg', quality: 0.85 })
  canvas.width = canvas.height = 0
  if (blob.type !== 'image/jpeg' || !blob.size || blob.size > 3 * 1024 * 1024) throw new Error('invalid jpeg')
  const bytes = new Uint8Array(await blob.arrayBuffer())
  let binary = ''
  for (let i = 0; i < bytes.length; i += 16384) binary += String.fromCharCode(...bytes.subarray(i, i + 16384))
  const image = `data:image/jpeg;base64,${btoa(binary)}`
  if (image.length > 4 * 1024 * 1024) throw new Error('image too large')
  return image
}

