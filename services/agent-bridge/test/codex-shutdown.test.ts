import assert from "node:assert/strict";
import { spawn } from "node:child_process";
import { once } from "node:events";
import { mkdtemp, readFile, rm, writeFile } from "node:fs/promises";
import { createServer } from "node:net";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { setTimeout as delay } from "node:timers/promises";
import { test } from "node:test";
import { fileURLToPath } from "node:url";

async function freePort(): Promise<number> {
  const server = createServer();
  server.listen(0, "127.0.0.1");
  await once(server, "listening");
  const port = (server.address() as { port: number }).port;
  await new Promise<void>((resolve) => server.close(() => resolve()));
  return port;
}

async function waitForHeartbeat(path: string): Promise<void> {
  for (let i = 0; i < 200; i++) {
    try { await readFile(path); return; } catch { await delay(20); }
  }
  throw new Error("検証用の子プロセスが起動しませんでした");
}

for (const mode of ["running", "initializing"] as const) {
  test(`${mode}中のSIGTERMでもapp-serverとSIGTERMを無視する子を止めてから終了する`, { timeout: 20000 }, async () => {
    const directory = await mkdtemp(join(tmpdir(), "codex-shutdown-test-"));
    const heartbeat = join(directory, "heartbeat");
    const pidFile = join(directory, "pid");
    const executable = join(directory, "codex");
    // 実mainの終了処理を検証する。CLIのログイン情報・設定・実モデルは使わない。
    await writeFile(executable, `#!${process.execPath}
import { createInterface } from "node:readline";
import { spawn } from "node:child_process";
import { writeFileSync } from "node:fs";
process.on("SIGTERM", () => {});
process.stdout.on("error", () => {});
writeFileSync(${JSON.stringify(pidFile)}, String(process.pid));
const send = message => process.stdout.write(JSON.stringify(message) + "\\n");
createInterface({ input: process.stdin }).on("line", line => {
  const message = JSON.parse(line);
  if (message.method === "initialize") {
    spawn(process.execPath, ["--input-type=module", "-e", ${JSON.stringify(`import { writeFileSync } from "node:fs"; process.on("SIGTERM", () => {}); setInterval(() => writeFileSync(${JSON.stringify(heartbeat)}, String(Date.now())), 20);`)}], { stdio: "ignore" });
    if (${JSON.stringify(mode)} === "running") send({ id: message.id, result: {} });
  } else if (message.method === "thread/start") {
    send({ id: message.id, result: { thread: { id: "11111111-2222-4333-8444-555555555555", cwd: ${JSON.stringify(directory)} } } });
  } else if (message.method === "turn/start") {
    send({ id: message.id, result: { turn: { id: "turn1", status: "inProgress", items: [] } } });
  } else if (message.method === "turn/interrupt") {
    // 応答しても完了しない場合にも、bridge自身の強制終了処理が必要になる。
    send({ id: message.id, result: {} });
  }
});
`, { mode: 0o755 });
    const port = await freePort();
    const bridge = spawn(process.execPath, [fileURLToPath(new URL("../src/main.ts", import.meta.url))], {
      // 親のサーバー用シークレットを検証用bridgeにも引き継がない。
      env: {
        PATH: process.env.PATH, HOME: directory, TMPDIR: directory,
        AGENT_BRIDGE_LISTEN: `127.0.0.1:${port}`,
        AGENT_BRIDGE_TOKEN: "shutdown-test-dummy-token",
        AGENT_BRIDGE_WORKDIRS: `test=${directory}`,
        AGENT_BRIDGE_EVENTS_URL: "http://127.0.0.1:1",
        AGENT_BRIDGE_CODEX_PATH: executable,
      },
      stdio: ["ignore", "pipe", "pipe"],
    });
    let stderr = "";
    bridge.stderr.on("data", (chunk) => { stderr += String(chunk); });
    const exited = once(bridge, "exit");
    let response: Promise<Response | Error> | undefined;
    try {
      await Promise.race([
        once(bridge.stdout, "data"),
        exited.then(() => { throw new Error(`bridgeが起動に失敗しました: ${stderr}`); }),
      ]);
      response = fetch(`http://127.0.0.1:${port}/codex/tasks`, {
        method: "POST",
        headers: { authorization: "Bearer shutdown-test-dummy-token", "content-type": "application/json", connection: "close" },
        body: JSON.stringify({ input: "検証用の作業" }),
        signal: AbortSignal.timeout(10000),
      }).catch((error: unknown) => error instanceof Error ? error : new Error(String(error)));
      await waitForHeartbeat(heartbeat);
      if (mode === "running") {
        const accepted = await response;
        assert.ok(accepted instanceof Response);
        assert.equal(accepted.status, 202);
        await accepted.arrayBuffer();
      }
      bridge.kill("SIGTERM");
      const [code, signal] = await exited;
      assert.equal(code, 0, stderr);
      assert.equal(signal, null);
      // プロセス終了の反映を待ち、終了後のheartbeatが更新されないことを確かめる。
      await delay(100);
      const stopped = await readFile(heartbeat, "utf8");
      await delay(150);
      assert.equal(await readFile(heartbeat, "utf8"), stopped, "bridge終了後も子プロセスが動いています");
      const pending = await response;
      if (pending instanceof Response && !pending.bodyUsed) await pending.arrayBuffer();
    } finally {
      bridge.kill("SIGKILL");
      try { process.kill(-Number(await readFile(pidFile, "utf8")), "SIGKILL"); } catch { /* 既に停止したプロセス群は残さない。 */ }
      await response;
      await rm(directory, { recursive: true, force: true });
    }
  });
}
