import assert from 'node:assert/strict';
import { spawnSync } from 'node:child_process';
import { chmodSync, existsSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { delimiter, join } from 'node:path';
import { fileURLToPath } from 'node:url';
import { parseEnv } from 'node:util';
import test from 'node:test';

const deploy = fileURLToPath(new URL('../deploy.sh', import.meta.url));

function runDeploy(t, source) {
  const dir = mkdtempSync(join(tmpdir(), 'playwright-mcp-deploy-'));
  t.after(() => rmSync(dir, { recursive: true, force: true }));
  const envFile = join(dir, '.env');
  const capture = join(dir, 'transferred.env');
  writeFileSync(envFile, source);
  writeFileSync(join(dir, 'docker'), '#!/bin/sh\nprintf "ssh://test-host\\n"\n');
  writeFileSync(join(dir, 'ssh'), `#!${process.execPath}
const fs = require('node:fs');
const input = fs.readFileSync(0);
if (process.argv.join(' ').includes('playwright-mcp.env.tmp'))
  fs.writeFileSync(process.env.PLAYWRIGHT_TEST_CAPTURE, input);
`);
  for (const command of ['docker', 'ssh']) chmodSync(join(dir, command), 0o700);
  const result = spawnSync('bash', [deploy, envFile], {
    encoding: 'utf8',
    env: {
      ...process.env,
      PATH: dir + delimiter + process.env.PATH,
      PLAYWRIGHT_MCP_EXTENSION_TOKEN: '古いシェルのトークン',
      PLAYWRIGHT_TEST_CAPTURE: capture,
    },
  });
  return { result, transferred: existsSync(capture) ? readFileSync(capture, 'utf8') : null };
}

test('シェルに古いトークンがあっても、指定した .env のトークンだけを転送する', (t) => {
  const { result, transferred } = runDeploy(t, 'PLAYWRIGHT_MCP_EXTENSION_TOKEN="ファイルのトークン"\nOTHER_SECRET=送らない\n');
  assert.equal(result.status, 0, result.stderr);
  assert.deepEqual({ ...parseEnv(transferred) }, { PLAYWRIGHT_MCP_EXTENSION_TOKEN: 'ファイルのトークン' });
  assert.ok(!result.stdout.includes('ファイルのトークン'));
});

test('指定した .env にトークンがなければ、シェルの値を転送せずに失敗する', (t) => {
  const { result, transferred } = runDeploy(t, 'OTHER_SECRET=送らない\n');
  assert.notEqual(result.status, 0);
  assert.equal(transferred, null);
  assert.match(result.stderr, /PLAYWRIGHT_MCP_EXTENSION_TOKEN/);
});
