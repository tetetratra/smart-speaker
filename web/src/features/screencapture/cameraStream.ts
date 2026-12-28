// 背面を指定できる機器には背面を要求し、方向のないカメラだけ既定の映像入力を使う。
export async function acquireCameraStream(media: MediaDevices = navigator.mediaDevices): Promise<MediaStream> {
  const size = { width: { ideal: 1280 }, height: { ideal: 720 } }
  let stream: MediaStream | undefined
  if (media.getSupportedConstraints().facingMode) {
    try {
      stream = await media.getUserMedia({ audio: false, video: { ...size, facingMode: { exact: 'environment' } } })
    } catch (error) {
      const failure = error as { name?: string; constraint?: string }
      // カメラの向きの制約を満たせない場合だけ、向きを持たない外付けカメラも候補にする。
      if (failure?.name !== 'OverconstrainedError' || failure.constraint !== 'facingMode') throw error
    }
  }
  stream ??= await media.getUserMedia({ audio: false, video: size })
  const track = stream.getVideoTracks()[0]
  const facing = track?.getSettings().facingMode
  if (!track || (facing !== undefined && facing !== 'environment')) {
    stream.getTracks().forEach(item => item.stop())
    throw new Error('背面または向きの指定がないカメラがありません')
  }
  return stream
}
