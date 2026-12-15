import assert from 'node:assert/strict';
import test from 'node:test';
import { spawnSync } from 'node:child_process';
import { mkdtempSync, rmSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { delimiter, join } from 'node:path';
import { fileURLToPath } from 'node:url';

const start = fileURLToPath(new URL('../start.sh', import.meta.url));

test('拡張トークンや Chrome の新規起動なしで CDP の共有接続を選ぶ', (t) => {
  const tmp = mkdtempSync(join(tmpdir(), 'speaker-cdp-'));
  t.after(() => rmSync(tmp, { force: true, recursive: true }));
  writeFileSync(join(tmp, 'ip'), '#!/bin/sh\nprintf "3: docker0 inet 172.17.0.1/16\\n"\n', { mode: 0o700 });
  writeFileSync(join(tmp, 'node'), `#!${process.execPath}\nprocess.stdout.write(JSON.stringify(process.argv.slice(2)));\n`, { mode: 0o700 });
  const env = { ...process.env, PATH: tmp + delimiter + process.env.PATH };
  delete env.PLAYWRIGHT_MCP_EXTENSION_TOKEN;
  const result = spawnSync('bash', [start], { env, encoding: 'utf8' });
  assert.equal(result.status, 0, result.stderr);
  assert.deepEqual(JSON.parse(result.stdout), [
    'node_modules/@playwright/mcp/cli.js',
    '--cdp-endpoint=remote-debugging://chrome', '--shared-browser-context',
    '--host', '172.17.0.1', '--port', '8931',
    '--allowed-hosts', 'host.docker.internal:8931',
  ]);
});
