import { getSessionInfo, getSessionMessages, listSessions, query, tagSession } from "@anthropic-ai/claude-agent-sdk";
import { loadConfig } from "./config.ts";
import { Notifier } from "./notifier.ts";
import { PermissionBroker } from "./permissions.ts";
import { createBridgeServer } from "./server.ts";
import { SessionReader } from "./sessions.ts";
import { TaskManager, childEnv } from "./tasks.ts";
import { connectCodex } from "./codex-rpc.ts";
import { CodexTasks } from "./codex-tasks.ts";
import { CodexSessions } from "./codex-sessions.ts";
import { TaskSlots } from "./task-slots.ts";
import type { Notify } from "./notifier.ts";

const config = loadConfig();
const notifier = new Notifier({ url: config.eventsURL, token: config.token });
const broker = new PermissionBroker(notifier.send, config.permissionTimeoutMs);
const slots = new TaskSlots(config.maxTasks);
const codexNotify: Notify = (event, deadline, signal) => notifier.send({ ...event, agent: "codex" }, deadline, signal);
const codexBroker = new PermissionBroker(codexNotify, config.permissionTimeoutMs);
const codexShutdown = new AbortController();
const codexConnections = new Set<Promise<void>>();
const connect = (initializing?: AbortSignal) => {
  const cancelled = new AbortController();
  const onAbort = () => cancelled.abort();
  initializing?.addEventListener("abort", onAbort, { once: true });
  if (initializing?.aborted) onAbort();
  const signal = AbortSignal.any([codexShutdown.signal, cancelled.signal]);
  const connection = connectCodex({ path: config.codexPath, env: childEnv(), cwd: config.workdirs[0].path, signal })
    // 接続後の取り消しは、CodexTasks の turn/interrupt に任せる。
    .finally(() => initializing?.removeEventListener("abort", onAbort));
  // 初期化中の接続も、プロセス群が止まるまで追跡する。
  const lifetime = connection.then((rpc) => new Promise<void>((resolve) => {
    rpc.onClose(() => { void rpc.close().then(resolve); });
  }), () => {});
  codexConnections.add(lifetime);
  void lifetime.then(() => codexConnections.delete(lifetime));
  return connection;
};
const codexTasks = new CodexTasks({ connect, workdirs: config.workdirs, slots, broker: codexBroker, notify: codexNotify, taskTimeoutMs: config.taskTimeoutMs });
const codexSessions = new CodexSessions(connect, config.workdirs, codexTasks);
let sessions: SessionReader;
const tasks = new TaskManager({
  query,
  tagSession,
  findSession: (id) => sessions.find(id),
  broker,
  notify: notifier.send,
  workdirs: config.workdirs,
  claudePath: config.claudePath,
  maxTasks: config.maxTasks,
  slots,
  taskTimeoutMs: config.taskTimeoutMs,
});
sessions = new SessionReader({ listSessions, getSessionInfo, getSessionMessages }, config.workdirs, tasks);

const server = createBridgeServer({ token: config.token, tasks, broker, sessions, codex: { tasks: codexTasks, sessions: codexSessions, broker: codexBroker } });
server.listen(config.listen.port, config.listen.host, () => {
  console.log(`agent-bridge: ${config.listen.host}:${config.listen.port} で待ち受けています（作業ディレクトリ: ${config.workdirs.map((w) => `${w.name}=${w.path}`).join(", ")}）`);
});

let stopping = false;
async function shutdown(): Promise<void> {
  if (stopping) return;
  stopping = true;
  // HTTP受付だけ先に閉じても、接続の初期化中や実行中の子プロセスは残る。
  tasks.shutdown();
  codexTasks.shutdown();
  codexShutdown.abort();
  const closed = new Promise<void>((resolve) => server.close(() => resolve()));
  const fallback = setTimeout(() => process.exit(0), 3000).unref();
  await Promise.all([closed, ...codexConnections]);
  clearTimeout(fallback);
  process.exit(0);
}
for (const signal of ["SIGINT", "SIGTERM"] as const) {
  process.on(signal, () => { void shutdown(); });
}
