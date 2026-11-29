import { spawn } from "node:child_process";
import { createInterface } from "node:readline";

// app-server の stdio は、1行に1件のJSON-RPCメッセージを送る。
// 使うメソッドとイベントの意味は呼び出し側に任せ、ここでは接続の寿命と応答待ちだけを管理する。
export interface CodexRPC {
  request<T>(method: string, params?: Record<string, unknown>): Promise<T>;
  onNotification(listener: (method: string, params: any) => void): () => void;
  onRequest(listener: (method: string, params: any) => Promise<unknown>): () => void;
  onClose(listener: (error: Error) => void): () => void;
  close(): Promise<void>;
}

export class CodexRPCError extends Error {
  code: number;
  constructor(code: number, message: string) {
    super(message);
    this.name = "CodexRPCError";
    this.code = code;
  }
}

export type CodexConnectOptions = {
  path?: string;
  cwd?: string;
  env?: NodeJS.ProcessEnv;
  signal?: AbortSignal;
  requestTimeoutMs?: number;
};

type Pending = {
  resolve: (value: unknown) => void;
  reject: (error: Error) => void;
  timer: NodeJS.Timeout;
};

const MAX_LINE_BYTES = 8 * 1024 * 1024;

export async function connectCodex(options: CodexConnectOptions = {}): Promise<CodexRPC> {
  const child = spawn(options.path ?? "codex", ["app-server", "--listen", "stdio://"], {
    cwd: options.cwd,
    env: options.env,
    // Mac/Linuxではプロセス群ごと止め、実行中のシェルやMCP子プロセスも残さない。
    detached: true,
    stdio: ["pipe", "pipe", "pipe"],
  });
  const pending = new Map<number, Pending>();
  const notifications = new Set<(method: string, params: any) => void>();
  const closeListeners = new Set<(error: Error) => void>();
  // onCloseの購読側がcloseを呼んでも、停止開始時点から同じ完了待ちを返す。
  let resolveStopped: () => void;
  const stopped = new Promise<void>((resolve) => { resolveStopped = resolve; });
  let requestListener: ((method: string, params: any) => Promise<unknown>) | undefined;
  let nextId = 0;
  let closed: Error | undefined;
  let bufferedBytes = 0;
  const timeoutMs = options.requestTimeoutMs ?? 15_000;
  const lines = createInterface({ input: child.stdout, crlfDelay: Infinity });

  const signalGroup = (signal: NodeJS.Signals) => {
    if (!child.pid) return;
    try {
      process.kill(-child.pid, signal);
    } catch (error) {
      if ((error as NodeJS.ErrnoException).code !== "ESRCH") {
        try { child.kill(signal); } catch { /* 終了済みのプロセスは再度止めなくてよい。 */ }
      }
    }
  };
  const onAbort = () => finish(new Error("Codex app-server の接続を中止しました", { cause: options.signal?.reason }));
  const finish = (error: Error) => {
    if (closed) return;
    closed = error;
    options.signal?.removeEventListener("abort", onAbort);
    for (const request of pending.values()) {
      clearTimeout(request.timer);
      request.reject(error);
    }
    pending.clear();
    lines.close();
    child.stdin.destroy();
    signalGroup("SIGTERM");
    // 親が先に終了しても子プロセスが残ることがあるため、exitでこの猶予タイマーを解除しない。
    // bridge本体が停止を待てるよう、SIGKILLの送信までPromiseを解決せず、タイマーもunrefしない。
    setTimeout(() => {
      signalGroup("SIGKILL");
      resolveStopped();
    }, 1000);
    for (const listener of closeListeners) {
      try { listener(error); } catch { /* 片付け中の購読側の例外は、ほかの購読者を止めない。 */ }
    }
    closeListeners.clear();
    notifications.clear();
    requestListener = undefined;
  };
  const write = (message: unknown) => {
    if (closed) throw closed;
    child.stdin.write(`${JSON.stringify(message)}\n`, (error) => {
      if (error) finish(new Error("Codex app-server へ送信できませんでした", { cause: error }));
    });
  };

  // readlineが改行前の文字列を際限なく保持しないよう、行の長さも監視する。
  child.stdout.setEncoding("utf8");
  child.stdout.prependListener("data", (chunk: string) => {
    if (closed) return;
    const parts = chunk.split("\n");
    for (let i = 0; i < parts.length; i++) {
      bufferedBytes += Buffer.byteLength(parts[i], "utf8");
      if (bufferedBytes > MAX_LINE_BYTES) {
        finish(new Error("Codex app-server の応答が行のサイズ上限を超えました"));
        return;
      }
      if (i < parts.length - 1) bufferedBytes = 0;
    }
  });
  child.on("error", (error) => finish(new Error("Codex app-server を起動できませんでした", { cause: error })));
  child.on("exit", (code, signal) => finish(new Error(`Codex app-server が終了しました（code=${code}, signal=${signal}）`)));
  child.stdin.on("error", (error) => finish(new Error("Codex app-server の入力が閉じられました", { cause: error })));
  child.stdout.on("error", (error) => finish(new Error("Codex app-server の応答を読めませんでした", { cause: error })));
  child.stdout.on("end", () => finish(new Error("Codex app-server の応答が途切れました")));
  // stderrには依頼文や認証情報が出る可能性があるため、読み捨ててパイプの詰まりだけを防ぐ。
  child.stderr.resume();
  child.stderr.on("error", () => {});

  lines.on("line", (line) => {
    if (closed) return;
    let message: any;
    try {
      message = JSON.parse(line);
      if (!message || typeof message !== "object" || Array.isArray(message)) throw new Error("object expected");
      if (typeof message.method === "string") {
        if (message.id !== undefined) {
          if (typeof message.id !== "number" && typeof message.id !== "string") throw new Error("invalid request id");
          const listener = requestListener;
          void Promise.resolve().then(() => {
            if (!listener) throw new CodexRPCError(-32601, `未対応のCodexリクエストです: ${message.method}`);
            return listener(message.method, message.params ?? {});
          }).then(
            (result) => { if (!closed) write({ id: message.id, result: result ?? null }); },
            (error: unknown) => {
              if (!closed) write({ id: message.id, error: { code: error instanceof CodexRPCError ? error.code : -32603, message: error instanceof Error ? error.message : "リクエストを処理できませんでした" } });
            },
          ).catch((error: unknown) => finish(error instanceof Error ? error : new Error(String(error))));
        } else {
          for (const listener of notifications) listener(message.method, message.params ?? {});
        }
        return;
      }
      if (typeof message.id !== "number" || (!("result" in message) && !("error" in message))) throw new Error("invalid response");
      if ("error" in message && (typeof message.error?.code !== "number" || typeof message.error?.message !== "string")) throw new Error("invalid RPC error");
      const request = pending.get(message.id);
      if (!request) return;
      pending.delete(message.id);
      clearTimeout(request.timer);
      if ("error" in message) {
        request.reject(new CodexRPCError(message.error.code, message.error.message));
      } else {
        request.resolve(message.result);
      }
    } catch (error) {
      finish(new Error("Codex app-server の応答形式が正しくありません", { cause: error }));
    }
  });

  const rpc: CodexRPC = {
    request<T>(method: string, params?: Record<string, unknown>): Promise<T> {
      if (closed) return Promise.reject(closed);
      return new Promise<T>((resolve, reject) => {
        const id = ++nextId;
        const timer = setTimeout(() => finish(new Error(`Codex app-server の応答が時間切れになりました: ${method}`)), timeoutMs);
        pending.set(id, { resolve: (value) => resolve(value as T), reject, timer });
        try { write({ id, method, ...(params === undefined ? {} : { params }) }); }
        catch (error) { finish(error instanceof Error ? error : new Error(String(error))); }
      });
    },
    onNotification(listener) {
      if (!closed) notifications.add(listener);
      return () => { notifications.delete(listener); };
    },
    onRequest(listener) {
      if (requestListener) throw new Error("Codexのリクエスト購読は1つだけ登録できます");
      if (!closed) requestListener = listener;
      return () => { if (requestListener === listener) requestListener = undefined; };
    },
    onClose(listener) {
      if (closed) listener(closed);
      else closeListeners.add(listener);
      return () => { closeListeners.delete(listener); };
    },
    close() {
      finish(new Error("Codex app-server との接続を閉じました"));
      return stopped;
    },
  };
  if (options.signal?.aborted) onAbort();
  else options.signal?.addEventListener("abort", onAbort, { once: true });
  try {
    await rpc.request("initialize", { clientInfo: { name: "smart-speaker-agent-bridge", version: "0.1.0" }, capabilities: { experimentalApi: false } });
    write({ method: "initialized" });
    return rpc;
  } catch (error) {
    await rpc.close();
    throw error;
  }
}
