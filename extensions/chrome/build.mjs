import { build } from 'esbuild';
import { resolve, dirname } from 'node:path';
import { fileURLToPath } from 'node:url';
import { createHash } from 'node:crypto';
import { readFile, readdir, writeFile, rename } from 'node:fs/promises';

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
// 実行ファイルの内容が同じならビルドIDも同じにする。全ファイルの生成完了後にIDを公開する。
const files = ['manifest.json', 'worker.js', 'offscreen.html', 'options.html', 'options.js', 'voice.js', 'panel.js',
  ...(await readdir(resolve(directory, 'src'))).filter(name => name.endsWith('.js') && !name.endsWith('.test.js')).map(name => `src/${name}`)];
const hash = createHash('sha256');
for (const file of files.sort()) {
  hash.update(file).update('\0').update(await readFile(resolve(directory, file))).update('\0');
}
const version = hash.digest('hex');
const marker = resolve(directory, 'build-info.json');
const temporary = `${marker}.${process.pid}.tmp`;
await writeFile(temporary, JSON.stringify({ version }) + '\n');
await rename(temporary, marker);
console.log(`Chromeに読み込むディレクトリ: ${directory}`);
