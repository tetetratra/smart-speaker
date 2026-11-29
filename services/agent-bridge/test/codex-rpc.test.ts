import assert from "node:assert/strict";
import { mkdtemp, writeFile, rm, readFile } from "node:fs/promises";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { setTimeout as delay } from "node:timers/promises";
import { after, before, test } from "node:test";
import { connectCodex, CodexRPCError, type CodexConnectOptions, type CodexRPC } from "../src/codex-rpc.ts";

let directory: string;
let executable: string;
const connections: CodexRPC[] = [];

before(async () => {
  directory = await mkdtemp(join(tmpdir(), "codex-rpc-test-"));
  executable = join(directory, "codex");
  // 実際のパイプを使う小さなapp-server。モデルやユーザーのCodex設定には触れない。
  await writeFile(executable, `#!${process.execPath}
import { createInterface } from "node:readline";
import { spawn } from "node:child_process";
const send = (message) => process.stdout.write(JSON.stringify(message) + "\\n");
const startChild = (heartbeat) => spawn(process.execPath, ["--input-type=module", "-e", 'import { writeFileSync } from "node:fs"; process.on("SIGTERM", () => {}); setInterval(() => writeFileSync(process.argv[1], String(Date.now())), 20);', heartbeat], {stdio: "ignore"});
let initialized = false;
let clientInfo;
const requests = new Map();
createInterface({input: process.stdin}).on("line", line => {
  const message = JSON.parse(line);
  if (!message.method) {
    const id = requests.get(message.id);
    requests.delete(message.id);
    send({id, result: message.result ?? {error: message.error}});
    return;
  }
  const {id, method, params = {}} = message;
  if (method === "initialize") {
    clientInfo = params.clientInfo;
    if (process.env.TEST_CODEX_INIT_HANG) {
      if (process.env.TEST_CODEX_INIT_HEARTBEAT) startChild(process.env.TEST_CODEX_INIT_HEARTBEAT);
      return;
    }
    send({id, result: {userAgent: "fake-codex"}});
  } else if (method === "initialized") initialized = true;
  else if (method === "check") send({id, result: {initialized, clientInfo, argv: process.argv.slice(2), cwd: process.cwd(), sampleEnv: process.env.TEST_CODEX_ENV}});
  else if (method === "notify") {
    const value = JSON.stringify({method: "turn/completed", params: {text: "日本語"}}) + "\\n";
    const bytes = Buffer.from(value);
    // UTF-8の文字の途中で分かれたdataイベントも読めることを確かめる。
    const cut = bytes.indexOf(Buffer.from("日本語")) + 1;
    process.stdout.write(bytes.subarray(0, cut));
    setTimeout(() => {process.stdout.write(bytes.subarray(cut)); send({id, result: true});}, 10);
  } else if (method === "ask") {
    requests.set("approval-1", id);
    send({id: "approval-1", method: params.method ?? "item/commandExecution/requestApproval", params: {command: "git status"}});
  } else if (method === "rpc-error") send({id, error: {code: -32602, message: "指定されたターンはありません"}});
  else if (method === "bad-error") send({id, error: {code: "wrong", message: "bad"}});
  else if (method === "crash") process.exit(7);
  else if (method === "malformed") process.stdout.write("not-json\\n");
  else if (method === "oversized") process.stdout.write("x".repeat(8 * 1024 * 1024 + 1));
  else if (method === "pid") send({id, result: process.pid});
  else if (method === "child") {
    startChild(params.heartbeat);
    send({id, result: true});
  }
  // hangは返事をせず、タイムアウトとcloseで応答待ちを解除する検証に使う。
});
`, { mode: 0o755 });
});

after(async () => {
  await Promise.all(connections.map((connection) => connection.close()));
  await rm(directory, { recursive: true, force: true });
});

async function connect(options: CodexConnectOptions = {}) {
  const rpc = await connectCodex({ path: executable, cwd: directory, ...options });
  connections.push(rpc);
  return rpc;
}

async function waitForHeartbeat(path: string): Promise<string> {
  for (let i = 0; i < 200; i++) {
    try { return await readFile(path, "utf8"); } catch { await delay(10); }
  }
  return await readFile(path, "utf8");
}

async function assertHeartbeatStopped(path: string) {
  const stopped = await readFile(path, "utf8");
  await delay(100);
  assert.equal(await readFile(path, "utf8"), stopped);
}

test("initializeとinitializedを送り、実行ファイル・作業場所・環境変数を指定する", async () => {
  const rpc = await connect({ env: { ...process.env, TEST_CODEX_ENV: "渡した値" } });
  const result = await rpc.request<Record<string, unknown>>("check");
  assert.equal(result.initialized, true);
  assert.deepEqual(result.clientInfo, { name: "smart-speaker-agent-bridge", version: "0.1.0" });
  assert.deepEqual(result.argv, ["app-server", "--listen", "stdio://"]);
  assert.equal(result.sampleEnv, "渡した値");
  assert.ok(String(result.cwd).endsWith(directory.replace(/^\/private/, "")));
  rpc.close();
});

test("分割されたJSON行の通知を読み、購読を解除できる", async () => {
  const rpc = await connect();
  const received: unknown[] = [];
  const off = rpc.onNotification((method, params) => received.push([method, params]));
  await rpc.request("notify");
  assert.deepEqual(received, [["turn/completed", { text: "日本語" }]]);
  off();
  await rpc.request("notify");
  assert.equal(received.length, 1);
  rpc.close();
});

test("サーバーからの承認リクエストへ応答し、未対応はmethod not foundを返す", async () => {
  const rpc = await connect();
  const off = rpc.onRequest(async (method, params) => {
    assert.equal(method, "item/commandExecution/requestApproval");
    assert.deepEqual(params, { command: "git status" });
    return { decision: "decline" };
  });
  assert.deepEqual(await rpc.request("ask"), { decision: "decline" });
  off();
  const unsupported = await rpc.request<{ error: { code: number } }>("ask", { method: "unknown/request" });
  assert.equal(unsupported.error.code, -32601);
  rpc.close();
});

test("逆リクエストのハンドラー失敗をエラー応答にする", async () => {
  const rpc = await connect();
  rpc.onRequest(async () => { throw new Error("PCで続けてください"); });
  const result = await rpc.request<{ error: { code: number; message: string } }>("ask");
  assert.deepEqual(result.error, { code: -32603, message: "PCで続けてください" });
  rpc.close();
});

test("RPCエラーのコードと本文を保持し、接続は継続する", async () => {
  const rpc = await connect();
  await assert.rejects(rpc.request("rpc-error"), (error: unknown) => error instanceof CodexRPCError && error.code === -32602 && error.message === "指定されたターンはありません");
  await rpc.request("check");
  rpc.close();
});

test("closeは全ての応答待ちを失敗させ、終了を一度だけ通知する", async () => {
  const rpc = await connect();
  let count = 0;
  let reentrantStop: Promise<void> | undefined;
  const off = rpc.onClose(() => { count++; reentrantStop = rpc.close(); });
  const first = assert.rejects(rpc.request("hang"), /接続を閉じました/);
  const second = assert.rejects(rpc.request("hang"), /接続を閉じました/);
  const stopping = rpc.close();
  assert.equal(stopping, rpc.close());
  assert.equal(stopping, reentrantStop);
  let stopped = false;
  void stopping.then(() => { stopped = true; });
  await Promise.all([first, second]);
  assert.equal(count, 1);
  assert.equal(stopped, false);
  off();
  await assert.rejects(rpc.request("check"), /接続を閉じました/);
  let late = false;
  rpc.onClose(() => { late = true; });
  assert.equal(late, true);
  await stopping;
  assert.equal(stopped, true);
});

for (const method of ["crash", "malformed", "bad-error", "oversized"] as const) {
  test(`${method}でも全ての応答待ちを残さない`, async () => {
    const rpc = await connect();
    const first = assert.rejects(rpc.request("hang"));
    const second = assert.rejects(rpc.request(method));
    await Promise.all([first, second]);
    await assert.rejects(rpc.request("check"));
  });
}

test("RPCの時間切れでは全ての応答待ちを解除する", async () => {
  const rpc = await connect({ requestTimeoutMs: 1000 });
  await Promise.all([
    assert.rejects(rpc.request("hang"), /時間切れ/),
    assert.rejects(rpc.request("hang"), /時間切れ/),
  ]);
});

test("initializeの時間切れと実行ファイル不在も失敗として返す", async () => {
  await assert.rejects(connectCodex({ path: executable, requestTimeoutMs: 100, env: { ...process.env, TEST_CODEX_INIT_HANG: "1" } }), /時間切れ/);
  await assert.rejects(connectCodex({ path: join(directory, "missing-codex") }), /起動できません/);
});

test("await close後はSIGTERMを無視する子プロセスも残さない", async () => {
  const rpc = await connect();
  const heartbeat = join(directory, "heartbeat");
  await rpc.request("child", { heartbeat });
  assert.ok(await waitForHeartbeat(heartbeat));
  await rpc.close();
  await assertHeartbeatStopped(heartbeat);
});

test("initialize中のabortは接続を失敗させ、子プロセスの停止まで待つ", async () => {
  const abort = new AbortController();
  const heartbeat = join(directory, "initialize-heartbeat");
  const connecting = connectCodex({ path: executable, signal: abort.signal, env: { ...process.env, TEST_CODEX_INIT_HANG: "1", TEST_CODEX_INIT_HEARTBEAT: heartbeat } });
  const rejected = assert.rejects(connecting, /接続を中止しました/);
  assert.ok(await waitForHeartbeat(heartbeat));
  abort.abort();
  await rejected;
  await assertHeartbeatStopped(heartbeat);
});

test("接続後のabortも応答待ちを失敗させ、closeで停止完了を待てる", async () => {
  const abort = new AbortController();
  const rpc = await connect({ signal: abort.signal });
  const heartbeat = join(directory, "ready-heartbeat");
  await rpc.request("child", { heartbeat });
  assert.ok(await waitForHeartbeat(heartbeat));
  let count = 0;
  rpc.onClose(() => { count++; });
  const rejected = assert.rejects(rpc.request("hang"), /接続を中止しました/);
  abort.abort();
  await rejected;
  await rpc.close();
  assert.equal(count, 1);
  await assertHeartbeatStopped(heartbeat);
});

test("接続前からabort済みでもプロセスを片付けてから失敗を返す", async () => {
  const abort = new AbortController();
  abort.abort();
  await assert.rejects(connectCodex({ path: executable, signal: abort.signal }), /接続を中止しました/);
});
