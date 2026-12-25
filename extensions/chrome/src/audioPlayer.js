import { createAudioPlayer as originalPlayer } from '../../../web/src/features/conversation/audioPlayer.ts';

// Chromeで受信トラックの復号が進まなかった検証結果に基づき、無音HTML audioにも接続する。
// 実音声と音量・再生完了の時計は既存Web Audioプレーヤーが担当する。
export function createAudioPlayer(volume, onError) {
  const report = onError;
  const player = originalPlayer(volume, report);
  let audio;
  function release() {
    if (!audio) return;
    audio.pause();
    audio.srcObject = null;
    audio.remove();
    audio = undefined;
  }
  return {
    ...player,
    attach(stream) {
      release();
      audio = document.createElement('audio');
      audio.muted = true;
      audio.srcObject = stream;
      document.body.append(audio);
      void audio.play().catch(error => report(`受信音声の再生を開始できません: ${error.message}`));
      player.attach(stream);
    },
    close() { release(); player.close(); },
  };
}
