import { realpathSync } from "node:fs";
import type { Workdir } from "./config.ts";
import type { CodexRPC } from "./codex-rpc.ts";
import { HttpError, type SessionList, type SessionMessages, type SessionTurn } from "./protocol.ts";
import { samePath, type TaskState } from "./sessions.ts";

// CLI 0.166.0 の公開 app-server v2 API のうち、bridge が読む項目。
// ~/.codex の記録形式や非公開データベースには依存しない。
export type CodexItem = {
  type: string;
  id: string;
  text?: string;
  phase?: string | null;
  content?: { type: string; text?: string }[];
  command?: string;
  changes?: { path: string; diff?: string }[];
};
export type CodexTurn = { id: string; status: string; items: CodexItem[]; error?: { message: string } | null };
export type CodexThread = {
  id: string; cwd: string; preview: string; name?: string | null;
  createdAt: number; updatedAt: number; originator?: string | null;
  threadSource?: string | null;
  gitInfo?: { branch?: string | null } | null;
};
export const CODEX_THREAD_SOURCE = "smart-speaker-agent-bridge";
export type ConnectCodex = (initializing?: AbortSignal) => Promise<CodexRPC>;

export function codexWorkdir(thread: Pick<CodexThread, "cwd">, workdirs: Workdir[]): Workdir | undefined {
  return workdirs.find((w) => samePath(w.path, thread.cwd));
}

export class CodexSessions {
  #connect: ConnectCodex;
  #workdirs: Workdir[];
  #tasks: TaskState;

  constructor(connect: ConnectCodex, workdirs: Workdir[], tasks: TaskState) {
    this.#connect = connect;
    this.#workdirs = workdirs;
    this.#tasks = tasks;
  }

  async list(limit: number): Promise<SessionList> {
    const rpc = await this.#connect();
    try {
      const cwd = [...new Set(this.#workdirs.flatMap((w) => [w.path, realpathSync(w.path)]))];
      const picked: CodexThread[] = [];
      let cursor: string | null = null;
      do {
        const page: { data: CodexThread[]; nextCursor: string | null } = await rpc.request("thread/list", {
          cwd, limit, cursor, sortKey: "updated_at", sourceKinds: ["cli", "vscode", "exec", "appServer"],
        });
        picked.push(...page.data.filter((t) => codexWorkdir(t, this.#workdirs)));
        cursor = page.nextCursor;
      } while (cursor && picked.length < limit);
      // CLI 0.166.0 の thread/list は threadSource を復元しないため、
      // 起動元だけは公式のメタデータ読み出しで補う。履歴本文は取得しない。
      const sources = await Promise.all(picked.slice(0, limit).map(async (t) => {
        const { thread } = await rpc.request<{ thread: CodexThread }>("thread/read", { threadId: t.id });
        return thread.threadSource;
      }));
      return {
        workdirs: this.#workdirs.map((w) => w.name),
        sessions: picked.slice(0, limit).map((thread, index) => {
          const task = this.#tasks.runningTask(thread.id);
          return {
            session_id: thread.id, workdir: codexWorkdir(thread, this.#workdirs)!.name,
            title: thread.name || thread.preview.slice(0, 200), first_prompt: thread.preview.slice(0, 200),
            created_at: new Date(thread.createdAt * 1000).toISOString(),
            last_modified: new Date(thread.updatedAt * 1000).toISOString(),
            git_branch: thread.gitInfo?.branch ?? undefined,
            from_smart_speaker: sources[index] === CODEX_THREAD_SOURCE,
            // 別 app-server の idle/notLoaded は、この bridge の実行状態を表さない。
            running: !!task, task_id: task?.id, pending_permissions: this.#tasks.pendingCount(thread.id),
          };
        }),
      };
    } finally { rpc.close(); }
  }

  async messages(sessionId: string, limit: number, offset: number): Promise<SessionMessages> {
    const rpc = await this.#connect();
    try {
      const { thread } = await rpc.request<{ thread: CodexThread }>("thread/read", { threadId: sessionId });
      const workdir = codexWorkdir(thread, this.#workdirs);
      if (!workdir) throw new HttpError(404, "セッションが見つかりません");
      const all: SessionTurn[] = [];
      let total = 0;
      let cursor: string | null = null;
      do {
        const page: { data: CodexTurn[]; nextCursor: string | null } = await rpc.request("thread/turns/list", {
          // full はツール結果も含むので、複数ターンを1応答に積まずに読む。
          // summary では途中の追加依頼が消えるため使わない。
          threadId: sessionId, limit: 1, cursor, sortDirection: "asc", itemsView: "full",
        });
        const messages = codexMessages(page.data);
        total += messages.length;
        all.push(...messages);
        // 件数だけ数え、表示候補より古い発言やツール結果の全文は保持しない。
        const extra = all.length - limit - offset;
        if (extra > 0) all.splice(0, extra);
        cursor = page.nextCursor;
      } while (cursor);
      const end = Math.max(all.length - offset, 0);
      const picked = all.slice(Math.max(0, end - limit), end);
      let length = 0;
      const messages: SessionTurn[] = [];
      for (const turn of picked.reverse()) {
        if (length + turn.text.length > 12000 && messages.length) break;
        length += turn.text.length;
        messages.unshift(turn);
      }
      return { session_id: sessionId, workdir: workdir.name, total, offset, messages };
    } finally { rpc.close(); }
  }
}

export function codexMessages(turns: CodexTurn[]): SessionTurn[] {
  const messages: SessionTurn[] = [];
  for (const turn of turns) {
    for (const item of turn.items) {
      if (item.type === "userMessage") {
        const text = item.content?.filter((c) => c.type === "text").map((c) => c.text ?? "").join("\n").trim();
        if (text) messages.push({ role: "user", text: text.slice(0, 1500) });
      } else if (item.type === "agentMessage" && item.text) {
        let text = item.text;
        try {
          const output = JSON.parse(text);
          if (typeof output.summary === "string" && Array.isArray(output.details)) {
            text = [output.summary, ...output.details.filter((d: unknown) => typeof d === "string")].join("\n");
          }
        } catch { /* 通常の返答もそのまま読める。 */ }
        messages.push({ role: "assistant", text: text.slice(0, 1500) });
      }
    }
  }
  return messages;
}
