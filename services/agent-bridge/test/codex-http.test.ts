import assert from "node:assert/strict";
import type { AddressInfo } from "node:net";
import { test, type TestContext } from "node:test";
import { createBridgeServer } from "../src/server.ts";

const TOKEN = "codex-http-test-token";

// 同じIDへの操作も、URLで選んだエージェントだけに届くことを確かめる。
function fakeAgent(agent: string, calls: unknown[][]) {
  return {
    tasks: {
      start: async (input: string, sessionId?: string, workdir?: string, context?: Record<string, unknown>) => {
        calls.push([agent, "start", input, sessionId, workdir, context]);
        return { status: "started" as const, task_id: `${agent}-task`, session_id: "session", workdir: agent };
      },
      cancel: (id: string) => void calls.push([agent, "cancel", id]),
      cancelSession: (id: string) => void calls.push([agent, "cancelSession", id]),
      get: (id: string) => {
        calls.push([agent, "get", id]);
        return id === "missing" ? undefined : { id: "task", sessionId: "session", status: `${agent}-running` };
      },
    },
    broker: {
      answer: (id: string, allow: boolean, message?: string) => void calls.push([agent, "answer", id, allow, message]),
      pendingFor: (id: string) => {
        calls.push([agent, "pendingFor", id]);
        return [{ request_id: `${agent}-permission`, tool: agent, expires_at: "2026-11-30T01:00:00Z" }];
      },
    },
    sessions: {
      list: async (limit: number) => {
        calls.push([agent, "list", limit]);
        return { workdirs: [agent], sessions: [] };
      },
      messages: async (id: string, limit: number, offset: number) => {
        calls.push([agent, "messages", id, limit, offset]);
        return { session_id: id, workdir: agent, total: 0, offset, messages: [] };
      },
    },
  };
}

async function startServer(t: TestContext, enableCodex = true) {
  const calls: unknown[][] = [];
  const server = createBridgeServer({
    token: TOKEN, ...fakeAgent("claude", calls),
    ...(enableCodex ? { codex: fakeAgent("codex", calls) } : {}), log: () => {},
  });
  await new Promise<void>((resolve) => server.listen(0, "127.0.0.1", resolve));
  t.after(() => new Promise<void>((resolve, reject) => server.close((error) => error ? reject(error) : resolve())));
  const base = `http://127.0.0.1:${(server.address() as AddressInfo).port}`;
  const call = (path: string, method = "GET", body?: unknown, token = TOKEN) => fetch(base + path, {
    method, headers: { authorization: `Bearer ${token}`, "content-type": "application/json" },
    ...(body === undefined ? {} : { body: JSON.stringify(body) }),
  });
  return { calls, call };
}

test("CodexとClaudeの作業・承認・一覧・会話は指定した実行先だけに届く", async (t) => {
  const { calls, call } = await startServer(t);
  for (const [agent, prefix] of [["claude", ""], ["codex", "/codex"]]) {
    const context = { delivery: "history_only", future: { text: "Claude Codeの元データ", items: [1, true] } };
    const accepted = await call(prefix + "/tasks", "POST", { input: "調べて", session_id: "session", workdir: "work", context });
    assert.equal(accepted.status, 202);
    assert.deepEqual(await accepted.json(), { status: "started", task_id: `${agent}-task`, session_id: "session", workdir: agent });
    assert.deepEqual(calls.splice(0), [[agent, "start", "調べて", "session", "work", context]]);

    const state = await call(prefix + "/tasks/task");
    assert.equal(state.status, 200);
    assert.deepEqual(await state.json(), {
      status: `${agent}-running`, session_id: "session",
      pending_permissions: [{ request_id: `${agent}-permission`, tool: agent, expires_at: "2026-11-30T01:00:00Z" }],
    });
    assert.deepEqual(calls.splice(0), [[agent, "get", "task"], [agent, "pendingFor", "task"]]);

    assert.equal((await call(prefix + "/permissions/permission", "POST", { allow: false, message: "今回は拒否" })).status, 204);
    assert.equal((await call(prefix + "/tasks/task/cancel", "POST")).status, 204);
    assert.equal((await call(prefix + "/sessions/session/cancel", "POST")).status, 204);
    assert.deepEqual(calls.splice(0), [[agent, "answer", "permission", false, "今回は拒否"], [agent, "cancel", "task"], [agent, "cancelSession", "session"]]);

    const list = await call(prefix + "/sessions?limit=7");
    assert.equal(list.status, 200);
    assert.deepEqual(await list.json(), { workdirs: [agent], sessions: [] });
    const messages = await call(prefix + "/sessions/session/messages?limit=3&offset=9");
    assert.equal(messages.status, 200);
    assert.deepEqual(await messages.json(), { session_id: "session", workdir: agent, total: 0, offset: 9, messages: [] });
    assert.deepEqual(calls.splice(0), [[agent, "list", 7], [agent, "messages", "session", 3, 9]]);
  }
});

test("Codexの認証・形式エラー・未知の作業でもClaude側を呼ばない", async (t) => {
  const { calls, call } = await startServer(t);
  assert.equal((await call("/codex/tasks", "POST", { input: "実行" }, "wrong")).status, 401);
  assert.equal((await call("/codex/permissions/permission", "POST", { allow: "yes" })).status, 400);
  assert.equal((await call("/codex/sessions?limit=0")).status, 400);
  assert.equal((await call("/codex-extra/tasks", "POST", { input: "実行" })).status, 404);
  assert.deepEqual(calls.splice(0), []);
  assert.equal((await call("/codex/tasks/missing")).status, 404);
  assert.deepEqual(calls.splice(0), [["codex", "get", "missing"]]);
});

test("Codex未設定は503になり、既存のClaude APIは利用できる", async (t) => {
  const { calls, call } = await startServer(t, false);
  assert.equal((await call("/codex/tasks", "POST", { input: "実行" }, "wrong")).status, 401);
  assert.equal((await call("/codex/tasks", "POST", { input: "実行" })).status, 503);
  assert.equal((await call("/codex/sessions")).status, 503);
  assert.equal((await call("/codex/permissions/permission", "POST", { allow: true })).status, 503);
  assert.deepEqual(calls.splice(0), []);
  assert.equal((await call("/tasks", "POST", { input: "Claudeで実行" })).status, 202);
  assert.deepEqual(calls.splice(0), [["claude", "start", "Claudeで実行", undefined, undefined, undefined]]);
});
