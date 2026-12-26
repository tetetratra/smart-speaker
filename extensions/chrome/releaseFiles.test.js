import test from 'node:test'
import assert from 'node:assert/strict'
import { build } from 'esbuild'
import { dirname } from 'node:path'
import { fileURLToPath } from 'node:url'
import { readFile } from 'node:fs/promises'
import { releaseFiles } from './releaseFiles.mjs'

const directory = dirname(fileURLToPath(import.meta.url))

test('署名版にはService Workerが読み込むすべての同梱モジュールが入る', async () => {
  const manifest = JSON.parse(await readFile(new URL('./manifest.json', import.meta.url), 'utf8'))
  const result = await build({
    absWorkingDir: directory,
    entryPoints: [manifest.background.service_worker],
    bundle: true,
    format: 'esm',
    platform: 'browser',
    write: false,
    metafile: true,
  })
  for (const file of Object.keys(result.metafile.inputs)) {
    assert.ok(releaseFiles.includes(file), `署名版に ${file} が含まれていません`)
  }
  for (const script of manifest.content_scripts.flatMap(entry => entry.js ?? [])) {
    assert.ok(releaseFiles.includes(script), `署名版に ${script} が含まれていません`)
  }
})
