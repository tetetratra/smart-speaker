import assert from "node:assert/strict";
import { mkdtemp, mkdir, realpath, rm, symlink } from "node:fs/promises";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { after, before, test } from "node:test";
import type { Workdir } from "../src/config.ts";
import type { CodexRPC } from "../src/codex-rpc.ts";
import { CODEX_THREAD_SOURCE, CodexSessions, codexMessages, type CodexThread, type CodexTurn } from "../src/codex-sessions.ts";
import { HttpError } from "../src/protocol.ts";
import type { TaskState } from "../src/sessions.ts";

type Call = { method: string; params?: Record<string, unknown> };

class FakeRPC implements CodexRPC {
  calls: Call[] = [];
  closed = 0;
  respond: (call: Call) => unknown;
  constructor(respond: (call: Call) => unknown) { this.respond = respond; }
  async request<T>(method: string, params?: Record<string, unknown>): Promise<T> {
    const call = { method, params };
    this.calls.push(call);
    return await this.respond(call) as T;
  }
  onNotification() { return () => {}; }
  onRequest() { return () => {}; }
  onClose() { return () => {}; }
  async close() { this.closed++; }
}

let directory: string;
let path: string;
let alias: string;
let outside: string;
let workdirs: Workdir[];
const noTasks: TaskState = { runningTask: () => undefined, pendingCount: () => 0 };

before(async () => {
  directory = await mkdtemp(join(tmpdir(), "codex-sessions-test-"));
  path = join(directory, "work");
  outside = join(directory, "other");
  alias = join(directory, "alias");
  await mkdir(path);
  await mkdir(outside);
  await symlink(path, alias, "dir");
  path = await realpath(path);
  workdirs = [{ name: "work", path: alias }];
});
after(async () => { await rm(directory, { recursive: true, force: true }); });

function thread(id: string, overrides: Partial<CodexThread> = {}): CodexThread {
  return { id, cwd: path, preview: `${id}の依頼`, createdAt: 100, updatedAt: 200, ...overrides };
}

function turn(id: string, user: string, assistant: string): CodexTurn {
  return { id, status: "completed", items: [
    { id: `${id}-u`, type: "userMessage", content: [{ type: "text", text: user }] },
    { id: `${id}-a`, type: "agentMessage", text: assistant },
  ] };
}

test("一覧はページをたどり、登録外の場所を除いて件数を満たす", async () => {
  const rpc = new FakeRPC(({ method, params }) => {
    if (method === "thread/read") {
      assert.ok(["newest", "older"].includes(String(params?.threadId)));
      return { thread: thread(String(params?.threadId)) };
    }
    assert.equal(method, "thread/list");
    assert.deepEqual(params?.cwd, [alias, path]);
    assert.equal(params?.limit, 2);
    assert.equal(params?.sortKey, "updated_at");
    assert.deepEqual(params?.sourceKinds, ["cli", "vscode", "exec", "appServer"]);
    if (!params?.cursor) return { data: [thread("unrelated", { cwd: outside }), thread("newest")], nextCursor: "page-2" };
    assert.equal(params.cursor, "page-2");
    return { data: [thread("older"), thread("oldest")], nextCursor: "page-3" };
  });
  const result = await new CodexSessions(async () => rpc, workdirs, noTasks).list(2);
  assert.deepEqual(result.workdirs, ["work"]);
  assert.deepEqual(result.sessions.map((s) => [s.session_id, s.workdir]), [["newest", "work"], ["older", "work"]]);
  assert.equal(rpc.calls.length, 4);
  assert.deepEqual(rpc.calls.filter((call) => call.method === "thread/read").map((call) => call.params?.threadId), ["newest", "older"]);
  assert.equal(rpc.closed, 1);
});

test("一覧の起動元、タイトル、日時と作業状態を正しく返す", async () => {
  const preview = "初めの依頼".repeat(60);
  const metadata = [
    { ...thread("running", { originator: "Codex Desktop", threadSource: CODEX_THREAD_SOURCE, name: "音声で依頼した作業", preview, gitInfo: { branch: "codex/example" } }), status: { type: "notLoaded" } },
    { ...thread("other-origin", { originator: CODEX_THREAD_SOURCE, threadSource: null, name: null }), status: { type: "active", activeFlags: ["waitingOnApproval"] } },
  ];
  const rpc = new FakeRPC(({ method, params }) => {
    if (method === "thread/read") {
      assert.notEqual(params?.includeTurns, true);
      return { thread: metadata.find((item) => item.id === params?.threadId) };
    }
    assert.equal(method, "thread/list");
    // CLI 0.166.0の一覧が起動元を落としても、公開メタデータ読取APIで補完する。
    return { data: metadata.map((item) => ({ ...item, threadSource: null })), nextCursor: null };
  });
  const tasks: TaskState = {
    runningTask: (id) => id === "running" ? { id: "task-1" } : undefined,
    pendingCount: (id) => id === "running" ? 2 : 0,
  };
  const result = await new CodexSessions(async () => rpc, workdirs, tasks).list(10);
  const [running, other] = result.sessions;
  assert.equal(running.title, "音声で依頼した作業");
  assert.equal(running.first_prompt, preview.slice(0, 200));
  assert.equal(running.created_at, "1970-01-01T00:01:40.000Z");
  assert.equal(running.last_modified, "1970-01-01T00:03:20.000Z");
  assert.equal(running.git_branch, "codex/example");
  assert.equal(running.from_smart_speaker, true);
  assert.equal(running.running, true);
  assert.equal(running.task_id, "task-1");
  assert.equal(running.pending_permissions, 2);
  assert.equal(other.title, "other-originの依頼");
  assert.equal(other.from_smart_speaker, false);
  assert.equal(other.running, false);
  assert.equal(other.task_id, undefined);
  assert.equal(other.pending_permissions, 0);
  assert.equal(rpc.closed, 1);
});

test("一覧に候補の子ディレクトリや同じ接頭辞の別場所を混ぜない", async () => {
  const rpc = new FakeRPC(() => ({ data: [thread("child", { cwd: join(path, "nested") }), thread("prefix", { cwd: `${path}-other` })], nextCursor: null }));
  const result = await new CodexSessions(async () => rpc, workdirs, noTasks).list(10);
  assert.deepEqual(result.sessions, []);
  assert.equal(rpc.closed, 1);
});

test("履歴は全ページを古い順に読み、新しい側からoffsetとlimitで取り出す", async () => {
  const rpc = new FakeRPC(({ method, params }) => {
    assert.equal(params?.threadId, "session-1");
    if (method === "thread/read") return { thread: thread("session-1", { cwd: `${path}/` }) };
    assert.equal(method, "thread/turns/list");
    assert.equal(params?.limit, 1);
    assert.equal(params?.sortDirection, "asc");
    assert.equal(params?.itemsView, "full");
    if (!params?.cursor) return { data: [turn("t1", "依頼1", "結果1")], nextCursor: "older-end" };
    if (params.cursor === "older-end") return { data: [turn("t2", "依頼2", "結果2")], nextCursor: "last" };
    assert.equal(params.cursor, "last");
    return { data: [turn("t3", "依頼3", "結果3")], nextCursor: null };
  });
  const result = await new CodexSessions(async () => rpc, workdirs, noTasks).messages("session-1", 3, 1);
  assert.deepEqual(result, {
    session_id: "session-1", workdir: "work", total: 6, offset: 1,
    messages: [{ role: "user", text: "依頼2" }, { role: "assistant", text: "結果2" }, { role: "user", text: "依頼3" }],
  });
  assert.equal(rpc.calls.length, 4);
  assert.equal(rpc.closed, 1);
});

test("登録外セッションは履歴のページを読む前に404にする", async () => {
  const rpc = new FakeRPC(({ method }) => {
    assert.equal(method, "thread/read");
    return { thread: thread("unrelated", { cwd: outside }) };
  });
  await assert.rejects(new CodexSessions(async () => rpc, workdirs, noTasks).messages("unrelated", 6, 0), (error: unknown) => error instanceof HttpError && error.status === 404);
  assert.equal(rpc.calls.length, 1);
  assert.equal(rpc.closed, 1);
});

test("同じターンの途中で追加された依頼も、会話として残す", () => {
  const result = codexMessages([{ id: "t1", status: "completed", items: [
    { id: "first", type: "userMessage", content: [{ type: "text", text: "最初の依頼" }] },
    { id: "draft", type: "agentMessage", phase: "commentary", text: "調べています" },
    { id: "steering", type: "userMessage", content: [{ type: "text", text: "ついでに追加の依頼" }] },
    { id: "output", type: "functionCallOutput", text: "大量のツール結果" },
    { id: "final", type: "agentMessage", phase: "final_answer", text: "両方終わりました" },
  ] }]);
  assert.deepEqual(result.map((m) => m.text), ["最初の依頼", "調べています", "ついでに追加の依頼", "両方終わりました"]);
});

test("会話だけを取り出し、思考・ツールの実行結果・画像だけの入力を除く", () => {
  const result = codexMessages([{ id: "t1", status: "completed", items: [
    { id: "u", type: "userMessage", content: [{ type: "text", text: "調べて" }, { type: "image" }, { type: "text", text: "この資料" }] },
    { id: "r", type: "reasoning", text: "公開しない思考" },
    { id: "c", type: "commandExecution", command: "cat secret", text: "秘密の実行結果" },
    { id: "o", type: "functionCallOutput", text: "ツールの生データ" },
    { id: "i", type: "userMessage", content: [{ type: "image" }] },
    { id: "a", type: "agentMessage", phase: "final_answer", text: JSON.stringify({ summary: "調査が終わりました", details: ["確認した資料", 42, "参考URL"] }) },
    { id: "m", type: "agentMessage", text: "追加の説明" },
  ] }]);
  assert.deepEqual(result, [
    { role: "user", text: "調べて\nこの資料" },
    { role: "assistant", text: "調査が終わりました\n確認した資料\n参考URL" },
    { role: "assistant", text: "追加の説明" },
  ]);
});

test("構造化結果ではないJSONも会話の原文として残す", () => {
  const texts = ['{"example":true}', "null", '"JSONの文字列"', "通常の返答"];
  const result = codexMessages([{ id: "t", status: "completed", items: texts.map((text, id) => ({ id: String(id), type: "agentMessage", text })) }]);
  assert.deepEqual(result.map((m) => m.text), texts);
});

test("1メッセージと履歴全体の文字数を抑え、新しい側を優先する", async () => {
  const turns: CodexTurn[] = Array.from({ length: 12 }, (_, index) => ({
    id: `t${index}`, status: "completed",
    items: [{ id: `a${index}`, type: "agentMessage", text: `${index}:` + "x".repeat(2000) }],
  }));
  assert.ok(codexMessages(turns).every((m) => m.text.length === 1500));
  const rpc = new FakeRPC(({ method }) => method === "thread/read" ? { thread: thread("s") } : { data: turns, nextCursor: null });
  const result = await new CodexSessions(async () => rpc, workdirs, noTasks).messages("s", 20, 2);
  assert.equal(result.total, 12);
  assert.equal(result.offset, 2);
  assert.equal(result.messages.length, 8);
  assert.equal(result.messages.reduce((sum, m) => sum + m.text.length, 0), 12000);
  assert.ok(result.messages[0].text.startsWith("2:"));
  assert.ok(result.messages.at(-1)?.text.startsWith("9:"));
  assert.equal(rpc.closed, 1);
});

test("offsetが履歴全体を超えたときは空の会話を返す", async () => {
  const rpc = new FakeRPC(({ method }) => method === "thread/read" ? { thread: thread("s") } : { data: [turn("t", "依頼", "結果")], nextCursor: null });
  const result = await new CodexSessions(async () => rpc, workdirs, noTasks).messages("s", 6, 100);
  assert.equal(result.total, 2);
  assert.equal(result.offset, 100);
  assert.deepEqual(result.messages, []);
  assert.equal(rpc.closed, 1);
});

test("一覧の途中のRPC失敗でも接続を閉じる", async () => {
  const failure = new Error("一覧を読み出せませんでした");
  const rpc = new FakeRPC(({ params }) => {
    if (params?.cursor) throw failure;
    return { data: [], nextCursor: "next" };
  });
  await assert.rejects(new CodexSessions(async () => rpc, workdirs, noTasks).list(10), (error: unknown) => error === failure);
  assert.equal(rpc.calls.length, 2);
  assert.equal(rpc.closed, 1);
});

test("一覧の起動元を補完するRPCが失敗しても接続を閉じる", async () => {
  const failure = new Error("セッションのメタデータを読み出せませんでした");
  const rpc = new FakeRPC(({ method }) => {
    if (method === "thread/read") throw failure;
    return { data: [thread("s")], nextCursor: null };
  });
  await assert.rejects(new CodexSessions(async () => rpc, workdirs, noTasks).list(10), (error: unknown) => error === failure);
  assert.equal(rpc.closed, 1);
});

test("履歴のメタデータ・後続ページのRPC失敗でも接続を閉じる", async () => {
  for (const failingMethod of ["thread/read", "thread/turns/list"]) {
    const failure = new Error(`${failingMethod}が失敗しました`);
    const rpc = new FakeRPC(({ method, params }) => {
      if (method === "thread/read") {
        if (failingMethod === method) throw failure;
        return { thread: thread("s") };
      }
      if (params?.cursor) throw failure;
      return { data: [turn("t", "依頼", "結果")], nextCursor: "next" };
    });
    await assert.rejects(new CodexSessions(async () => rpc, workdirs, noTasks).messages("s", 6, 0), (error: unknown) => error === failure);
    assert.equal(rpc.closed, 1);
  }
});
