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
export function panelState(state, config, pageURL, live) {
  // 接続先・機能の実状態は同一オリジンにだけ返す。吹き出しの既存表示は維持する。
  const { serverURL, audioConnection, connection, browserReady, cameraStatus, mic, recognition, ...display } = state ?? {};
  const voiceStatus = voiceAnnouncement(config, live, pageURL);
  if (voiceStatus === undefined) return display;
  const matching = !!live && sameOrigin(config.serverURL, live.serverURL);
  const cameraInUse = matching && config.cameraEnabled === true && ['starting', 'on'].includes(live.cameraStatus);
  const extensionActive = matching && (
    ((config.voiceEnabled || config.cameraEnabled) && live.connection === 'online') ||
    (config.browserEnabled && live.browserReady === true)
  );
  return { ...display, voiceStatus, voiceOrigin: new URL(config.serverURL).origin,
    ...(config.deviceKey ? { deviceKey: config.deviceKey } : {}), extensionActive: !!extensionActive, cameraInUse: !!cameraInUse };
}
