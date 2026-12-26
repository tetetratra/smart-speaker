import { execFileSync } from 'node:child_process';
import { createHash, createPublicKey, generateKeyPairSync } from 'node:crypto';
import { readFile, writeFile, mkdir, mkdtemp, rm, rename, stat, realpath } from 'node:fs/promises';
import { existsSync } from 'node:fs';
import { resolve, dirname, relative, isAbsolute } from 'node:path';
import { fileURLToPath } from 'node:url';
import { homedir, tmpdir } from 'node:os';

const directory = dirname(fileURLToPath(import.meta.url));
const root = resolve(directory, '../..');
const origin = new URL(process.argv[2] ?? '');
if (origin.protocol !== 'https:' || origin.username || origin.password || origin.search || origin.hash || origin.pathname !== '/') {
  throw new Error('HTTPSの公開オリジンを指定してください（パスや認証情報なし）');
}
const updateURL = new URL('/chrome-extension/updates.xml', origin).href;
const release = resolve(root, 'web/public/chrome-extension');
const keyPath = resolve(process.env.SMART_SPEAKER_EXTENSION_SIGNING_KEY ?? resolve(homedir(), '.config/smart-speaker/chrome-extension.pem'));
// 署名鍵はDockerのビルドコンテキストにも配信ディレクトリにも入れない。
await mkdir(dirname(keyPath), { recursive:true, mode:0o700 });
const actualKey = existsSync(keyPath) ? await realpath(keyPath) : resolve(await realpath(dirname(keyPath)), keyPath.split('/').at(-1));
const fromRoot = relative(await realpath(root), actualKey);
if (!isAbsolute(fromRoot) && !fromRoot.startsWith('..' + '/')) throw new Error('署名鍵はリポジトリ外に配置してください');
let previous;
if (existsSync(resolve(release, 'version.json'))) {
  previous = JSON.parse(await readFile(resolve(release, 'version.json'), 'utf8'));
  if (!/^[a-p]{32}$/.test(previous.id) || !/^1\.\d{1,5}\.\d{1,5}$/.test(previous.version)
    || previous.package !== `smart-speaker-${previous.version}.crx`) throw new Error('前回の配信情報が不正です');
}
if (!existsSync(keyPath)) {
  if (previous) throw new Error('既存の配信に対応する署名鍵がありません');
  const { privateKey } = generateKeyPairSync('rsa', { modulusLength:2048, privateKeyEncoding:{type:'pkcs8',format:'pem'}, publicKeyEncoding:{type:'spki',format:'pem'} });
  await writeFile(keyPath, privateKey, { mode:0o600, flag:'wx' });
}
if ((await stat(keyPath)).mode & 0o077) throw new Error('署名鍵のアクセス権限を0600にしてください');
const publicKey = createPublicKey(await readFile(keyPath)).export({ type:'spki', format:'der' });
const id = createHash('sha256').update(publicKey).digest('hex').slice(0,32).replace(/[0-9a-f]/g, n => String.fromCharCode(97 + parseInt(n,16)));
if (previous && previous.id !== id) throw new Error('前回と異なる署名鍵です');
await import('./build.mjs');
// 実際に配布するファイルだけをパックする。テスト・ソース・ビルドツールは含めない。
const files = ['manifest.json','worker.js','src/browser.js','offscreen.html','options.html','options.js','voice.js','panel.js'];
const hash=createHash('sha256').update(updateURL);
for (const file of files) hash.update(file).update('\0').update(await readFile(resolve(directory,file))).update('\0');
const digest=hash.digest('hex');
if (previous?.digest === digest && existsSync(resolve(release,previous.package)) && existsSync(resolve(release,'updates.xml')) && existsSync(resolve(release,`${id}.json`))) {
  console.log(`Chrome拡張 ${previous.version}: 変更なし (${id})`);
  process.exit(0);
}
// CRXのバージョンは16bitの数値4成分まで。デプロイ時刻から単調増加させる。
const prev = previous ? Number(previous.version.split('.')[1])*65536 + Number(previous.version.split('.')[2]) : 0;
const now=Math.max(Math.floor(Date.now()/1000),prev+1);
const version=`1.${Math.floor(now/65536)}.${now%65536}`;
const browser=process.env.CHROME_BIN ?? (process.platform==='darwin' ? '/Applications/Google Chrome.app/Contents/MacOS/Google Chrome' : 'google-chrome');
const work=await mkdtemp(resolve(tmpdir(),'speaker-crx-'));
try {
  const staged=resolve(work,'extension');
  for(const file of files){const target=resolve(staged,file);await mkdir(dirname(target),{recursive:true});await writeFile(target,await readFile(resolve(directory,file)));}
  const manifest=JSON.parse(await readFile(resolve(staged,'manifest.json'),'utf8'));
  Object.assign(manifest,{version,update_url:updateURL});
  await writeFile(resolve(staged,'manifest.json'),JSON.stringify(manifest));
  execFileSync(browser,['--headless',`--user-data-dir=${resolve(work,'profile')}`,`--pack-extension=${staged}`,`--pack-extension-key=${keyPath}`],{stdio:'pipe',timeout:60_000});
  const packageName=`smart-speaker-${version}.crx`;
  const out=resolve(work,'release');await mkdir(out);
  await writeFile(resolve(out,packageName),await readFile(`${staged}.crx`));
  const codebase=new URL(`/chrome-extension/${packageName}`,origin).href;
  await writeFile(resolve(out,'updates.xml'),`<?xml version="1.0" encoding="UTF-8"?>\n<gupdate xmlns="http://www.google.com/update2/response" protocol="2.0"><app appid="${id}"><updatecheck codebase="${codebase}" version="${version}"/></app></gupdate>\n`);
  await writeFile(resolve(out,'version.json'),JSON.stringify({id,version,digest,package:packageName})+'\n');
  await writeFile(resolve(out,`${id}.json`),JSON.stringify({external_update_url:updateURL})+'\n');
  await mkdir(release,{recursive:true});
  for(const name of [packageName,`${id}.json`,'updates.xml','version.json']) {
    const temp=resolve(release,`.${name}.tmp`);await writeFile(temp,await readFile(resolve(out,name)));await rename(temp,resolve(release,name));
  }
  if(previous?.package && previous.package !== packageName) await rm(resolve(release,previous.package),{force:true});
  console.log(`Chrome拡張 ${version}: ${id}\n初回インストール用: ${new URL(`/chrome-extension/${id}.json`,origin).href}`);
} finally { await rm(work,{recursive:true,force:true}); }
