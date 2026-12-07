import { randomUUID } from "node:crypto";
import type { Workdir } from "./config.ts";
import type { CodexRPC } from "./codex-rpc.ts";
import { CODEX_THREAD_SOURCE, codexWorkdir, type CodexItem, type CodexThread, type CodexTurn, type ConnectCodex } from "./codex-sessions.ts";
import type { Notify } from "./notifier.ts";
import type { PermissionBroker } from "./permissions.ts";
import { HttpError, type TaskAccepted } from "./protocol.ts";
import type { TaskSlots } from "./task-slots.ts";
import { APPEND_SYSTEM_PROMPT, OUTPUT_SCHEMA } from "./tasks.ts";

type Task = {
  id: string; sessionId: string; turnId?: string; workdir: Workdir;
  status: "running" | "completed" | "failed";
  abort: AbortController; rpc?: CodexRPC; context?: Record<string, unknown>;
};
type Deps = {
  connect: ConnectCodex; workdirs: Workdir[]; slots: TaskSlots;
  broker: PermissionBroker; notify: Notify; taskTimeoutMs: number;
  startTimeoutMs?: number;
};

// 1作業ごとに app-server を所有し、終了時に接続と子プロセスも閉じる。
export class CodexTasks {
  #tasks = new Map<string, Task>();
  #deps: Deps;
  constructor(deps: Deps) { this.#deps = deps; }

  async start(input: string, sessionId?: string, workdirName?: string, context?: Record<string, unknown>): Promise<TaskAccepted> {
    input = input?.trim() ?? "";
    if (!input || input.length > 20000) throw new HttpError(400, "input は1〜20000文字で指定してください");
    const resume = sessionId?.trim() || undefined;
    if (resume && !/^[0-9a-f]{8}(?:-[0-9a-f]{4}){3}-[0-9a-f]{12}$/i.test(resume)) throw new HttpError(400, "session_id の形式が正しくありません");
    const current = resume ? this.runningTask(resume) : undefined;
    if (current) {
      if (!current.turnId || !current.rpc || current.abort.signal.aborted) throw new HttpError(409, "このセッションは開始中か終了中なので、追加の依頼を受け付けられません");
      try {
        await current.rpc.request("turn/steer", { threadId: resume, expectedTurnId: current.turnId, input: textInput(input) });
      } catch {
        throw new HttpError(409, "追加の依頼を受け付けられませんでした。作業の状態を確かめてから再度依頼してください");
      }
      return { status: "appended", task_id: current.id, session_id: current.sessionId, workdir: current.workdir.name };
    }
    const workdir = workdirName?.trim() ? this.#deps.workdirs.find((w) => w.name === workdirName.trim()) : this.#deps.workdirs[0];
    if (!workdir) throw new HttpError(400, `作業ディレクトリが見つかりません。候補: ${this.#deps.workdirs.map((w) => w.name).join(", ")}`);
    const release = this.#deps.slots.acquire();
    const task: Task = {
      id: randomUUID(), sessionId: resume ?? "", workdir, status: "running", abort: new AbortController(),
      context: context === undefined ? undefined : structuredClone(context),
    };
    // await より前に予約し、同じセッションの同時再開と上限のすり抜けを防ぐ。
    this.#tasks.set(task.id, task);
    const timer = setTimeout(() => task.abort.abort("timeout"), this.#deps.taskTimeoutMs);
    // Go クライアントの10秒の待ち時間を超えてから、依頼だけが動き出さないようにする。
    let startTimedOut = false;
    const preparation = setTimeout(() => {
      startTimedOut = true;
      task.abort.abort("startup-timeout");
      task.rpc?.close();
    }, this.#deps.startTimeoutMs ?? 8000);
    try {
      const rpc = await this.#deps.connect(task.abort.signal);
      task.rpc = rpc;
      if (task.abort.signal.aborted) throw new Error("開始前に作業が中止されました");
      if (resume) {
        const { thread } = await rpc.request<{ thread: CodexThread }>("thread/read", { threadId: resume });
        const found = codexWorkdir(thread, this.#deps.workdirs);
        if (!found) throw new HttpError(404, "セッションが見つかりません");
        task.workdir = found;
      }
      const params = {
        cwd: task.workdir.path, sandbox: "workspace-write", approvalPolicy: "on-request", approvalsReviewer: "auto_review",
        developerInstructions: APPEND_SYSTEM_PROMPT + "\n声で回答できない選択式の質問や計画承認は使わず、必要な確認は結果に書いてください。",
      };
      const { thread } = await rpc.request<{ thread: CodexThread }>(resume ? "thread/resume" : "thread/start", {
        ...params, ...(resume ? { threadId: resume, excludeTurns: true } : { threadSource: CODEX_THREAD_SOURCE }),
      });
      task.sessionId = thread.id;
      if (task.abort.signal.aborted) throw new Error("開始前に作業が中止されました");
      clearTimeout(preparation);
      void this.#run(task, input, release).finally(() => { clearTimeout(timer); release(); });
      return { status: "started", task_id: task.id, session_id: task.sessionId, workdir: task.workdir.name };
    } catch (error) {
      clearTimeout(timer);
      clearTimeout(preparation);
      task.status = "failed";
      task.rpc?.close();
      this.#tasks.delete(task.id);
      release();
      if (startTimedOut) throw new HttpError(504, "Codex の起動が時間切れになりました。Mac と Codex CLI の状態を確認してください");
      throw error;
    }
  }

  runningTask(sessionId: string): Task | undefined {
    return [...this.#tasks.values()].find((t) => t.sessionId === sessionId && t.status === "running");
  }
  pendingCount(sessionId: string): number {
    const task = this.runningTask(sessionId);
    return task ? this.#deps.broker.pendingFor(task.id).length : 0;
  }
  get(id: string): Task | undefined { return this.#tasks.get(id); }
  cancel(id: string): void {
    const task = this.#tasks.get(id);
    if (!task || task.status !== "running") throw new HttpError(404, "実行中の作業が見つかりません");
    task.abort.abort();
  }
  cancelSession(id: string): void {
    const task = this.runningTask(id);
    if (!task) throw new HttpError(404, "このセッションで実行中の作業はありません");
    task.abort.abort();
  }
  shutdown(): void { for (const task of this.#tasks.values()) task.abort.abort(); }

  async #run(task: Task, input: string, release: () => void): Promise<void> {
    const rpc = task.rpc!;
    const items = new Map<string, CodexItem>();
    const denials: string[] = [];
    let finalText = "";
    let finish!: (turn: CodexTurn) => void;
    let fail!: (error: Error) => void;
    const completed = new Promise<CodexTurn>((resolve, reject) => { finish = resolve; fail = reject; });
    // turn/start の応答より先に到着する完了通知も、この時点から受け取る。
    const offNotification = rpc.onNotification((method, params) => {
      if (params.threadId !== task.sessionId) return;
      if (method === "turn/started") task.turnId = params.turn.id;
      if (method === "item/started" || method === "item/completed") {
        const item = params.item as CodexItem;
        items.set(item.id, item);
        if (item.type === "agentMessage" && item.phase !== "commentary" && item.text) finalText = item.text;
      }
      if (method === "turn/completed") finish(params.turn);
    });
    const offClose = rpc.onClose(fail);
    const offRequest = rpc.onRequest(async (method, params) => {
      if (params.threadId !== task.sessionId) throw new Error("対象外のセッションの承認依頼です");
      const supported = ["item/commandExecution/requestApproval", "item/fileChange/requestApproval", "item/permissions/requestApproval"];
      if (!supported.includes(method)) {
        const error = new Error(`Codex の対話 ${method} には対応していません。PC でセッションを開いて続けてください`);
        fail(error);
        throw error;
      }
      const permission = method === "item/permissions/requestApproval";
      const fileChange = method === "item/fileChange/requestApproval";
      const display: Record<string, unknown> = permission
        ? { cwd: params.cwd, permissions: params.permissions }
        : fileChange
          ? { paths: items.get(params.itemId)?.changes?.map((c) => c.path), grant_root: params.grantRoot }
          : { command: params.command, cwd: params.cwd, network: params.networkApprovalContext };
      // Go 側が承認対象を省略せず表示できる上限を守る。対象が不明なまま尋ねない。
      if ((fileChange && !(display.paths as unknown[] | undefined)?.length) ||
          (!fileChange && !permission && !params.command && !params.networkApprovalContext) ||
          Buffer.byteLength(JSON.stringify(display), "utf8") > 1400) {
        fail(new Error("承認対象を音声側へ十分に表示できません。PC でセッションを開いて続けてください"));
        return permission ? { permissions: {}, scope: "turn" } : { decision: "decline" };
      }
      const answer = await this.#deps.broker.request({
        taskId: task.id, sessionId: task.sessionId, tool: method, input: display,
        description: typeof params.reason === "string" ? params.reason : undefined,
        context: task.context, signal: task.abort.signal,
      });
      const allow = answer.behavior === "allow";
      if (!allow) denials.push(method);
      if (permission) {
        const requested = params.permissions ?? {};
        return { permissions: allow ? Object.fromEntries(Object.entries(requested).filter(([, value]) => value != null)) : {}, scope: "turn" };
      }
      return { decision: allow ? "accept" : "decline" };
    });
    let killTimer: NodeJS.Timeout | undefined;
    const onAbort = () => {
      // interrupt が無応答でも、接続を閉じて作業全体を終了させる。
      if (task.turnId) void rpc.request("turn/interrupt", { threadId: task.sessionId, turnId: task.turnId }).catch(() => {});
      killTimer = setTimeout(() => { rpc.close(); fail(new Error("Codex の作業を中止しました")); }, 1000);
    };
    task.abort.signal.addEventListener("abort", onAbort, { once: true });
    // start RPC のエラーを待っている間に終了イベントが失敗しても未処理拒否にしない。
    void completed.catch(() => {});
    let outcome: { type: "completed"; summary: string; details: string[]; permission_denials?: string[] } | { type: "failed"; error: string };
    try {
      if (task.abort.signal.aborted) throw new Error("作業を中止しました");
      const { turn } = await rpc.request<{ turn: CodexTurn }>("turn/start", {
        threadId: task.sessionId, input: textInput(input), outputSchema: OUTPUT_SCHEMA,
        approvalPolicy: "on-request", approvalsReviewer: "auto_review",
        sandboxPolicy: { type: "workspaceWrite", writableRoots: [task.workdir.path], networkAccess: false, excludeTmpdirEnvVar: false, excludeSlashTmp: false },
      });
      task.turnId ??= turn.id;
      // 起動中のキャンセルでは turnId がまだなかったので、応答後に interrupt する。
      if (task.abort.signal.aborted && !killTimer) onAbort();
      const result = await completed;
      if (task.abort.signal.aborted) throw new Error("作業を中止しました");
      if (result.status !== "completed") throw new Error(result.error?.message || `Codex の作業が ${result.status} で終了しました`);
      const output = JSON.parse(finalText);
      if (typeof output.summary !== "string" || !output.summary.trim() || !Array.isArray(output.details) || output.details.some((d: unknown) => typeof d !== "string")) {
        throw new Error("Codex の結果が summary・details の形式ではありません");
      }
      outcome = { type: "completed", summary: output.summary.trim().slice(0, 600), details: output.details.slice(0, 10).map((d: string) => d.slice(0, 300)), ...(denials.length ? { permission_denials: denials.slice(0, 10) } : {}) };
    } catch (error) {
      outcome = { type: "failed", error: task.abort.signal.aborted
        ? task.abort.signal.reason === "timeout" ? "時間の上限に達したので作業を止めました" : "作業を中止しました"
        : String(error).slice(0, 500) };
    } finally {
      clearTimeout(killTimer);
      task.abort.signal.removeEventListener("abort", onAbort);
      this.#deps.broker.rejectTask(task.id);
      offNotification(); offRequest(); offClose();
      rpc.close();
    }
    task.status = outcome.type;
    release();
    // 通知の再送中は同時実行枠を占有しない。
    void this.#deps.notify({ ...outcome, task_id: task.id, session_id: task.sessionId, request: input.slice(0, 100), ...(task.context === undefined ? {} : { context: task.context }) }, new Date(Date.now() + 30 * 60 * 1000));
    setTimeout(() => this.#tasks.delete(task.id), 10 * 60 * 1000).unref();
  }
}

function textInput(text: string) { return [{ type: "text", text }]; }
