import assert from 'node:assert/strict';
import { spawnSync } from 'node:child_process';
import { chmodSync, mkdtempSync, rmSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { delimiter, join } from 'node:path';
import { fileURLToPath } from 'node:url';
import test from 'node:test';

test('キオスク指定を加え、MCP の接続 URL とプロファイル指定をそのまま Chrome へ渡す', (t) => {
  const dir = mkdtempSync(join(tmpdir(), 'playwright-chrome-kiosk-'));
  t.after(() => rmSync(dir, { recursive: true, force: true }));
  const chrome = join(dir, 'google-chrome');
  writeFileSync(chrome, `#!${process.execPath}
process.stdout.write(JSON.stringify(process.argv.slice(2)));
`);
  chmodSync(chrome, 0o700);
  const args = ['--profile-directory=Default', 'chrome-extension://test/connect.html?token=test&client=two%20words'];
  const launcher = fileURLToPath(new URL('../chrome-kiosk.sh', import.meta.url));
  const result = spawnSync('bash', [launcher, ...args], {
    encoding: 'utf8',
    env: { ...process.env, PATH: dir + delimiter + process.env.PATH },
  });
  assert.equal(result.status, 0, result.stderr);
  assert.deepEqual(JSON.parse(result.stdout), ['--kiosk', ...args]);
});
