import assert from 'node:assert/strict';
import { spawnSync } from 'node:child_process';
import { chmodSync, mkdtempSync, rmSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { delimiter, join } from 'node:path';
import { fileURLToPath } from 'node:url';
import test from 'node:test';

test('通知バーを非表示にする指定を加え、MCP の接続 URL とプロファイル指定をそのまま Chrome へ渡す', (t) => {
  const dir = mkdtempSync(join(tmpdir(), 'playwright-chrome-launch-'));
  t.after(() => rmSync(dir, { recursive: true, force: true }));
  const chrome = join(dir, 'google-chrome');
  writeFileSync(chrome, `#!${process.execPath}
process.stdout.write(JSON.stringify(process.argv.slice(2)));
`);
  chmodSync(chrome, 0o700);
  const args = ['--profile-directory=Default', 'chrome-extension://test/connect.html?token=test&client=two%20words'];
  const launcher = fileURLToPath(new URL('../chrome-launch.sh', import.meta.url));
  const result = spawnSync('bash', [launcher, ...args], {
    encoding: 'utf8',
    env: { ...process.env, PATH: dir + delimiter + process.env.PATH },
  });
  assert.equal(result.status, 0, result.stderr);
  assert.deepEqual(JSON.parse(result.stdout), ['--silent-debugger-extension-api', ...args]);
});
