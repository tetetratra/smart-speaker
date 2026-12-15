"""Keep one independent MCP browser client alive across speaker server restarts."""

import http.client
import json
import signal
import subprocess
from pathlib import Path
from threading import Event


class Session:
    def __init__(self, address, port=8931, host="host.docker.internal:8931"):
        self.address = address
        self.port = port
        self.headers = {
            "Host": host,
            "Accept": "application/json, text/event-stream",
            "Content-Type": "application/json",
        }
        self.request_id = 0

    def call(self, method, params=None, *, notification=False):
        self.request_id += 1
        message = {"jsonrpc": "2.0", "method": method}
        if params is not None:
            message["params"] = params
        if not notification:
            message["id"] = self.request_id
        connection = http.client.HTTPConnection(self.address, self.port, timeout=45)
        try:
            connection.request("POST", "/mcp", json.dumps(message), self.headers)
            response = connection.getresponse()
            session_id = response.getheader("Mcp-Session-Id")
            if session_id:
                self.headers["Mcp-Session-Id"] = session_id
            if notification and response.status == 202:
                return None
            if response.status != 200:
                raise RuntimeError(f"MCP HTTP {response.status}")
            if "text/event-stream" in (response.getheader("Content-Type") or ""):
                for line in response:
                    if line.startswith(b"data:"):
                        reply = json.loads(line[5:])
                        if reply.get("id") == self.request_id:
                            break
                else:
                    raise RuntimeError("MCP の応答がありません。")
            else:
                reply = json.load(response)
            if "error" in reply or reply.get("result", {}).get("isError"):
                raise RuntimeError(f"MCP の {method} が失敗しました。")
            return reply["result"]
        finally:
            connection.close()

    def initialize(self):
        result = self.call("initialize", {
            "protocolVersion": "2025-03-26",
            "capabilities": {},
            "clientInfo": {"name": "smart-speaker-browser-keeper", "version": "1"},
        })
        self.headers["MCP-Protocol-Version"] = result["protocolVersion"]
        self.call("notifications/initialized", notification=True)

    def retain_browser(self):
        # initialize/ping だけでは共有ブラウザの利用者にならない。
        self.call("tools/call", {"name": "browser_tabs", "arguments": {"action": "list"}})

    def close(self):
        if "Mcp-Session-Id" not in self.headers:
            return
        connection = http.client.HTTPConnection(self.address, self.port, timeout=2)
        try:
            connection.request("DELETE", "/mcp", headers=self.headers)
            connection.getresponse().close()
        except (OSError, http.client.HTTPException):
            pass  # MCP が終了済みなら、そのセッションも残っていない。
        finally:
            connection.close()


def run():
    output = subprocess.check_output(["ip", "-4", "-j", "addr", "show", "docker0"])
    address = next(item["local"] for item in json.loads(output)[0]["addr_info"] if item["family"] == "inet")
    discovery = Path.home() / ".config/google-chrome/DevToolsActivePort"
    stop = Event()
    for signum in (signal.SIGTERM, signal.SIGINT):
        signal.signal(signum, lambda *_: stop.set())
    session = None
    last_discovery = None
    refused_discovery = None
    try:
        while not stop.is_set():
            try:
                generation = discovery.stat().st_mtime_ns
            except FileNotFoundError:
                generation = None
            if generation != last_discovery:
                if session:
                    session.close()
                    session = None
                last_discovery = generation
                refused_discovery = None
            if generation is not None and generation != refused_discovery:
                if session is None:
                    candidate = Session(address)
                    try:
                        candidate.initialize()
                    except (OSError, http.client.HTTPException, RuntimeError, ValueError) as error:
                        candidate.close()
                        print(f"Playwright MCP を待っています: {error}", flush=True)
                    else:
                        try:
                            candidate.retain_browser()
                        except (OSError, http.client.HTTPException, RuntimeError, ValueError):
                            candidate.close()
                            refused_discovery = generation
                            print("Chrome に接続できません。許可設定を確認して接続保持サービスを再起動してください。", flush=True)
                        else:
                            session = candidate
                            print("Playwright の共有接続を保持しました。", flush=True)
                else:
                    try:
                        session.call("ping")
                    except (OSError, http.client.HTTPException, RuntimeError, ValueError):
                        session.close()
                        session = None
            stop.wait(15 if session else 5)
    finally:
        if session:
            session.close()


if __name__ == "__main__":
    run()
