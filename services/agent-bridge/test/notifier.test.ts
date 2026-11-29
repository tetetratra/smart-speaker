import assert from "node:assert/strict";
import { test } from "node:test";
import { Notifier } from "../src/notifier.ts";
import type { EventInput } from "../src/protocol.ts";

const event = { agent: "claude" as const, type: "failed" as const, task_id: "t1", session_id: "s1", error: "x", request: "r" };

test("両エージェントの承認・完了・失敗に送信元を必ず付ける", async () => {
  const events: EventInput[] = [
    { type: "failed", task_id: "t", session_id: "s", request: "依頼", error: "失敗" },
    { type: "completed", task_id: "t", session_id: "s", request: "依頼", summary: "完了", details: [] },
    { type: "permission_request", task_id: "t", session_id: "s", request_id: "r", tool: "Bash", input: {}, expires_at: new Date(60000).toISOString() },
  ];
  for (const agent of ["claude", "codex"] as const) {
    const { n, bodies } = notifier([202, 202, 202]);
    const notify = n.forAgent(agent);
    for (const input of events) await notify(input, new Date(60000));
    assert.deepEqual(bodies.map((b) => b.agent), [agent, agent, agent]);
    assert.deepEqual(bodies.map((b) => b.type), events.map((e) => e.type));
  }
});

function notifier(statuses: (number | Error)[], now = () => 0) {
  const bodies: Record<string, unknown>[] = [];
  const headers: string[] = [];
  const fake = (async (_url: string, init: RequestInit) => {
    bodies.push(JSON.parse(String(init.body)));
    headers.push(String((init.headers as Record<string, string>).authorization));
    const status = statuses.shift()!;
    if (status instanceof Error) throw status;
    return new Response(null, { status });
  }) as typeof fetch;
  return { n: new Notifier({ url: "http://x", token: "tok", fetch: fake, sleep: async () => {}, now, log: () => {} }), bodies, headers };
}

test("失敗したら同じ event_id で再送する", async () => {
  const { n, bodies, headers } = notifier([new Error("down"), 503, 202]);
  assert.equal(await n.send(event, new Date(60_000)), true);
  assert.equal(bodies.length, 3);
  assert.ok(bodies[0].event_id);
  assert.ok(bodies.every((b) => b.event_id === bodies[0].event_id));
  assert.equal(headers[0], "Bearer tok");
});

test("4xxは再送しない", async () => {
  const { n, bodies } = notifier([401]);
  assert.equal(await n.send(event, new Date(60_000)), false);
  assert.equal(bodies.length, 1);
});

test("contextの未知キーと入れ子は同じevent_idの再送でも保持する", async () => {
  const context = { delivery: "history_only", automation_id: "a1", unknown: { values: [null, 1, "あ"] } };
  const { n, bodies } = notifier([new Error("down"), 503, 202]);
  assert.equal(await n.send({ ...event, context }, new Date(60_000)), true);
  assert.equal(bodies.length, 3);
  assert.deepEqual(bodies[0].context, context);
  assert.deepEqual(bodies[1], bodies[0]);
  assert.deepEqual(bodies[2], bodies[0]);
});

test("中止されたら再送しない", async () => {
  const { n, bodies } = notifier([503, 503, 503]);
  const abort = new AbortController();
  const sent = n.send(event, new Date(60_000), abort.signal);
  abort.abort();
  assert.equal(await sent, false);
  assert.equal(bodies.length, 1);
});

test("期限を過ぎたらあきらめる", async () => {
  const { n, bodies } = notifier([503, 503], () => 10_000);
  assert.equal(await n.send(event, new Date(5_000)), false);
  assert.equal(bodies.length, 1);
});
