// 署名版に配信するファイルだけを列挙する。検証コードやビルドツールは含めない。
export const releaseFiles = [
  'manifest.json', 'worker.js', 'src/browser.js', 'src/voiceStatus.js',
  'offscreen.html', 'options.html', 'options.js', 'voice.js', 'panel.js', 'ui.html', 'ui.js',
]
