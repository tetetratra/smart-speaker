import assert from "node:assert/strict";
import { setImmediate, setTimeout as delay } from "node:timers/promises";
import { test } from "node:test";
import type { CodexRPC } from "../src/codex-rpc.ts";
import { CodexTasks } from "../src/codex-tasks.ts";
import { PermissionBroker } from "../src/permissions.ts";
import { HttpError, type EventInput } from "../src/protocol.ts";
import { TaskSlots } from "../src/task-slots.ts";
import { TaskManager } from "../src/tasks.ts";

const SESSION = "11111111-2222-4333-8444-555555555555";
const WORKDIRS = [{ name: "work", path: "/work" }, { name: "speaker", path: "/speaker" }];
const TURN = { id: "turn1", status: "inProgress", items: [] };
class RPC implements CodexRPC {
  calls: [string, Record<string, unknown> | undefined][] = [];
  closed = false;
  notifications = new Set<(method: string, params: any) => void>();
  requests?: (method: string, params: any) => Promise<unknown>;
  closures = new Set<(error: Error) => void>();
  cwd = "/speaker";
  steerError = false;
  onStart?: () => void;
  async request<T>(method: string, params?: Record<string, unknown>): Promise<T> {
    this.calls.push([method, params]);
    if (method === "thread/read" || method === "thread/start" || method === "thread/resume") return { thread: { id: SESSION, cwd: this.cwd } } as T;
    if (method === "turn/start") { this.emit("turn/started", { turn: TURN }); this.onStart?.(); return { turn: TURN } as T; }
    if (method === "turn/interrupt") this.done("interrupted");
    if (method === "turn/steer" && this.steerError) throw new Error("no active turn");
    return {} as T;
  }
  onNotification(listener: (method: string, params: any) => void) { this.notifications.add(listener); return () => { this.notifications.delete(listener); }; }
  onRequest(listener: (method: string, params: any) => Promise<unknown>) { this.requests = listener; return () => { this.requests = undefined; }; }
  onClose(listener: (error: Error) => void) { this.closures.add(listener); return () => { this.closures.delete(listener); }; }
  async close() { this.closed = true; }
  emit(method: string, params: any) { for (const listener of this.notifications) listener(method, { threadId: SESSION, ...params }); }
  output(text = JSON.stringify({ summary: "終わりました", details: ["確認済み"] }), phase = "final_answer") {
    this.emit("item/completed", { turnId: TURN.id, item: { id: "output", type: "agentMessage", text, phase } });
  }
  done(status = "completed") { this.emit("turn/completed", { turn: { ...TURN, status } }); }
  async ask(method: string, params: any = {}) { return this.requests!(method, { threadId: SESSION, turnId: TURN.id, itemId: "item1", ...params }); }
}
function setup(options: { timeout?: number; startTimeout?: number; slots?: TaskSlots; permissionTimeout?: number; connect?: () => Promise<CodexRPC> } = {}) {
  const rpc = new RPC();
  const events: EventInput[] = [];
  let done!: () => void;
  const finished = new Promise<void>((resolve) => { done = resolve; });
  const notify = async (event: EventInput) => { events.push(event); if (event.type !== "permission_request") done(); return true; };
  const broker = new PermissionBroker(notify, options.permissionTimeout ?? 1000);
  const tasks = new CodexTasks({ connect: options.connect ?? (async () => rpc), workdirs: WORKDIRS, slots: options.slots ?? new TaskSlots(1), broker, notify, taskTimeoutMs: options.timeout ?? 60000, startTimeoutMs: options.startTimeout });
  return { rpc, events, broker, tasks, finished };
}

test("新規依頼はsandbox・自動審査・構造化出力を指定し、応答前の完了も一度だけ通知する", async () => {
  const s = setup();
  s.rpc.onStart = () => { s.rpc.output(); s.rpc.done(); s.rpc.done(); };
  const context = { delivery: "history_only", nested: { values: [1, 2] } };
  const expected = structuredClone(context);
  const starting = s.tasks.start("調べて", undefined, "work", context);
  context.nested.values.push(3);
  const accepted = await starting;
  await s.finished;
  assert.equal(accepted.session_id, SESSION);
  assert.equal(accepted.workdir, "work");
  assert.deepEqual(s.events, [{ type: "completed", summary: "終わりました", details: ["確認済み"], task_id: accepted.task_id, session_id: SESSION, request: "調べて", context: expected }]);
  const start = s.rpc.calls.find(([m]) => m === "thread/start")![1]!;
  assert.equal(start.approvalPolicy, "on-request");
  assert.equal(start.approvalsReviewer, "auto_review");
  assert.equal(start.sandbox, "workspace-write");
  assert.equal(start.model, undefined);
  const turn = s.rpc.calls.find(([m]) => m === "turn/start")![1]!;
  assert.equal(turn.approvalPolicy, "on-request");
  assert.equal(turn.approvalsReviewer, "auto_review");
  assert.deepEqual(turn.sandboxPolicy, { type: "workspaceWrite", writableRoots: ["/work"], networkAccess: false, excludeTmpdirEnvVar: false, excludeSlashTmp: false });
  assert.ok(turn.outputSchema);
  assert.ok(s.rpc.closed);
});

test("再開は元の候補ディレクトリで自動審査を指定し、作業中の追加はsteer成功後だけ受け付ける", async () => {
  const s = setup();
  const first = await s.tasks.start("続き", SESSION, "work");
  assert.equal(first.workdir, "speaker");
  const resume = s.rpc.calls.find(([m]) => m === "thread/resume")![1]!;
  assert.equal(resume.approvalPolicy, "on-request");
  assert.equal(resume.approvalsReviewer, "auto_review");
  assert.equal(resume.sandbox, "workspace-write");
  const turn = s.rpc.calls.find(([m]) => m === "turn/start")![1]!;
  assert.equal(turn.approvalPolicy, "on-request");
  assert.equal(turn.approvalsReviewer, "auto_review");
  assert.deepEqual(turn.sandboxPolicy, { type: "workspaceWrite", writableRoots: ["/speaker"], networkAccess: false, excludeTmpdirEnvVar: false, excludeSlashTmp: false });
  const appended = await s.tasks.start("ついで", SESSION);
  assert.deepEqual(appended, { ...first, status: "appended" });
  assert.deepEqual(s.rpc.calls.find(([m]) => m === "turn/steer")![1], { threadId: SESSION, expectedTurnId: "turn1", input: [{ type: "text", text: "ついで" }] });
  s.rpc.steerError = true;
  await assert.rejects(s.tasks.start("終わり際", SESSION), (e: HttpError) => e.status === 409);
  s.rpc.output(); s.rpc.done(); await s.finished;
  assert.equal(s.events.length, 1);
});

test("候補外の再開・不正入力は実行せず、失敗した準備の同時実行枠を戻す", async () => {
  const s = setup();
  s.rpc.cwd = "/other";
  await assert.rejects(s.tasks.start("続き", SESSION), (e: HttpError) => e.status === 404);
  assert.ok(s.rpc.closed);
  assert.ok(!s.rpc.calls.some(([m]) => m === "turn/start"));
  await assert.rejects(s.tasks.start(""), (e: HttpError) => e.status === 400);
  await assert.rejects(s.tasks.start("a".repeat(20001)), (e: HttpError) => e.status === 400);
  await assert.rejects(s.tasks.start("続き", "bad-id"), (e: HttpError) => e.status === 400);
  s.rpc.cwd = "/work";
  await s.tasks.start("新規");
  s.rpc.output(); s.rpc.done(); await s.finished;
});

test("起動準備中も共通枠を予約し、Claude側も上限をすり抜けない", async () => {
  const slots = new TaskSlots(1);
  let connect!: (rpc: CodexRPC) => void;
  const s = setup({ slots, connect: () => new Promise((resolve) => { connect = resolve; }) });
  const starting = s.tasks.start("Codex");
  const claude = new TaskManager({ slots, maxTasks: 1, taskTimeoutMs: 1000, workdirs: WORKDIRS, broker: s.broker, notify: async () => true, findSession: async () => undefined, tagSession: async () => {}, query: async function* () {} });
  await assert.rejects(claude.start("Claude"), (e: HttpError) => e.status === 429);
  await assert.rejects(s.tasks.start("別のCodex"), (e: HttpError) => e.status === 429);
  connect(s.rpc); await starting;
  s.rpc.output(); s.rpc.done(); await s.finished; await setImmediate();
  const release = slots.acquire(); release(); release();
});

test("完了通知を受けた直後に、同時実行枠を次の作業へ使える", async () => {
  const slots = new TaskSlots(1);
  const s = setup({ slots }); await s.tasks.start("最初");
  s.rpc.output(); s.rpc.done(); await s.finished;
  const release = slots.acquire();
  release();
});

test("起動待ちが期限を過ぎたら、遅れて接続できても作業を開始しない", async () => {
  const slots = new TaskSlots(1);
  let connected!: (rpc: CodexRPC) => void;
  const s = setup({ slots, startTimeout: 5, connect: () => new Promise((resolve) => { connected = resolve; }) });
  const rejected = assert.rejects(s.tasks.start("遅い起動"), (e: HttpError) => e.status === 504);
  await delay(10);
  connected(s.rpc); await rejected;
  assert.ok(s.rpc.closed);
  assert.deepEqual(s.rpc.calls, []);
  const release = slots.acquire(); release();
});

test("コマンドとネットワークの対象を承認通知へ渡し、許可は一度のacceptにする", async () => {
  const s = setup();
  const accepted = await s.tasks.start("確認", undefined, undefined, { future: { value: 1 } });
  const answer = s.rpc.ask("item/commandExecution/requestApproval", { command: null, cwd: "/work", networkApprovalContext: { host: "example.com", protocol: "https" } });
  const event = s.events[0];
  assert.equal(event.type, "permission_request");
  if (event.type !== "permission_request") return;
  assert.equal(event.task_id, accepted.task_id);
  assert.deepEqual(event.context, { future: { value: 1 } });
  assert.deepEqual(event.input, { command: null, cwd: "/work", network: { host: "example.com", protocol: "https" } });
  s.broker.answer(event.request_id, true);
  assert.deepEqual(await answer, { decision: "accept" });
  s.rpc.output(); s.rpc.done(); await s.finished;
});

test("file承認はstarted itemの対象を表示し、拒否を最終通知にも含める", async () => {
  const s = setup(); await s.tasks.start("変更");
  s.rpc.emit("item/started", { item: { id: "item1", type: "fileChange", changes: [{ path: "/work/a.txt", diff: "huge".repeat(1000) }] } });
  const answering = s.rpc.ask("item/fileChange/requestApproval", { grantRoot: "/work" });
  const event = s.events[0]; assert.equal(event.type, "permission_request");
  if (event.type !== "permission_request") return;
  assert.deepEqual(event.input, { paths: ["/work/a.txt"], grant_root: "/work" });
  s.broker.answer(event.request_id, false);
  assert.deepEqual(await answering, { decision: "decline" });
  s.rpc.output(); s.rpc.done(); await s.finished;
  assert.ok(s.events[1].type === "completed" && s.events[1].permission_denials?.length === 1);
});

test("permissions承認は要求されたnon-null権限だけをturn範囲で許可する", async () => {
  const s = setup(); await s.tasks.start("権限");
  const answering = s.rpc.ask("item/permissions/requestApproval", { cwd: "/work", permissions: { network: { enabled: true }, fileSystem: null } });
  const event = s.events[0]; if (event.type !== "permission_request") assert.fail();
  s.broker.answer(event.request_id, true);
  assert.deepEqual(await answering, { permissions: { network: { enabled: true } }, scope: "turn" });
  s.rpc.output(); s.rpc.done(); await s.finished;
});

test("承認が期限切れなら拒否になり、保留を残さない", async () => {
  const s = setup({ permissionTimeout: 5 }); await s.tasks.start("権限");
  const answer = await s.rpc.ask("item/permissions/requestApproval", { permissions: { network: { enabled: true }, fileSystem: null } });
  assert.deepEqual(answer, { permissions: {}, scope: "turn" });
  assert.equal(s.tasks.pendingCount(SESSION), 0);
  s.rpc.output(); s.rpc.done(); await s.finished;
});

test("表示できない大きな承認対象は尋ねずに拒否し、PCでの続行を案内する", async () => {
  const s = setup(); await s.tasks.start("確認");
  assert.deepEqual(await s.rpc.ask("item/commandExecution/requestApproval", { command: "x".repeat(2000) }), { decision: "decline" });
  await s.finished;
  assert.equal(s.events.length, 1);
  assert.ok(s.events[0].type === "failed" && s.events[0].error.includes("PC"));
});

test("未対応の質問は失敗通知にし、返事待ちで止まり続けない", async () => {
  const s = setup(); await s.tasks.start("確認");
  await assert.rejects(s.rpc.ask("item/tool/requestUserInput"), /PC/);
  await s.finished;
  assert.equal(s.events[0].type, "failed");
  assert.ok(s.rpc.closed);
});

for (const mode of ["cancel", "timeout", "crash", "invalid-output", "failed-turn"] as const) {
  test(`${mode}は失敗を一度通知し、承認と接続を片付ける`, async () => {
    const s = setup({ timeout: mode === "timeout" ? 10 : undefined });
    const accepted = await s.tasks.start("確認");
    if (mode === "cancel") s.tasks.cancelSession(SESSION);
    if (mode === "crash") for (const listener of s.rpc.closures) listener(new Error("crash"));
    if (mode === "invalid-output") { s.rpc.output("invalid"); s.rpc.done(); }
    if (mode === "failed-turn") s.rpc.done("failed");
    await s.finished; await setImmediate();
    assert.equal(s.events.length, 1);
    assert.equal(s.events[0].type, "failed");
    assert.equal(s.tasks.get(accepted.task_id)?.status, "failed");
    assert.equal(s.tasks.pendingCount(SESSION), 0);
    assert.ok(s.rpc.closed);
    if (mode === "timeout") assert.ok(s.events[0].type === "failed" && s.events[0].error.includes("時間の上限"));
  });
}
