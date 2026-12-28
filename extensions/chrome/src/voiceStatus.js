// サーバー設定と生きているOffscreenのWebRTCを照合する。
// 拡張の音声状態は同じ接続先オリジンを開いている通常のタブにだけ返す。
export function sameOrigin(serverURL, pageURL) {
  if (!serverURL || !pageURL) return false;
  try { return new URL(serverURL).origin === new URL(pageURL).origin; }
  catch { return false; }
}
export function voiceAnnouncement(config, state, pageURL) {
  if (!sameOrigin(config.serverURL, pageURL)) return;
  if (!config.voiceEnabled || !state || !sameOrigin(config.serverURL, state.serverURL)) return 'unavailable';
  if (state.audioConnection === 'online') return 'ready';
  if (state.audioConnection === 'connecting') return 'pending';
  return 'unavailable';
}
export function panelState(state, voiceStatus, configuredURL, deviceKey) {
  // 接続先とWebRTCの状態は既存の表示データに含めない。
  const { serverURL, audioConnection, ...display } = state ?? {};
  return voiceStatus === undefined ? display : { ...display, voiceStatus, voiceOrigin: new URL(configuredURL).origin, ...(deviceKey ? { deviceKey } : {}) };
}
