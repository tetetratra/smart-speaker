import { build } from 'esbuild';
import { resolve, dirname } from 'node:path';
import { fileURLToPath } from 'node:url';

const directory = dirname(fileURLToPath(import.meta.url));
await build({
  entryPoints: [resolve(directory, 'src/offscreen.js')],
  outfile: resolve(directory, 'voice.js'), bundle: true, format: 'esm',
  plugins: [{ name: 'extension-adapters', setup(builder) {
    builder.onResolve({ filter: /shared\/backend\.ts$/ }, () => ({ path: resolve(directory, 'src/backend.js') }));
    builder.onResolve({ filter: /audioPlayer\.ts$/ }, args => args.importer.endsWith('/voiceSession.ts')
      ? { path: resolve(directory, 'src/audioPlayer.js') } : undefined);
  } }],
});
await build({entryPoints:[resolve(directory,'src/panel.js')],outfile:resolve(directory,'panel.js'),bundle:true,loader:{'.css':'text'}});
await build({entryPoints:[resolve(directory,'src/options.js')],outfile:resolve(directory,'options.js'),bundle:true,format:'esm'});
await build({entryPoints:[resolve(directory,'src/ui.js')],outfile:resolve(directory,'ui.js'),bundle:true,format:'esm',loader:{'.css':'text'}});
console.log(`Chromeに読み込むディレクトリ: ${directory}`);
