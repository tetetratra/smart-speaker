import io
import json
import unittest
from unittest.mock import patch

from keeper import Session


class Response(io.BytesIO):
    def __init__(self, status=200, *, headers=None, body=b""):
        super().__init__(body)
        self.status = status
        self.headers = headers or {}

    def getheader(self, name):
        return self.headers.get(name)


class KeeperTest(unittest.TestCase):
    @patch("keeper.http.client.HTTPConnection")
    def test_retains_a_browser_on_the_same_mcp_session(self, connection):
        wire = connection.return_value
        wire.getresponse.side_effect = [
            Response(headers={"Mcp-Session-Id": "test-session"}, body=b'{"id":1,"result":{"protocolVersion":"2025-03-26"}}'),
            Response(202),
            Response(headers={"Content-Type": "text/event-stream"}, body=b'data: {"id":3,"result":{"content":[]}}\n\n'),
            Response(body=b'{"id":4,"result":{}}'),
            Response(200),
        ]
        session = Session("172.17.0.1")
        session.initialize()
        session.retain_browser()
        session.call("ping")
        session.close()
        requests = [call.args for call in wire.request.call_args_list]
        self.assertEqual([json.loads(req[2])["method"] for req in requests[:-1]],
                         ["initialize", "notifications/initialized", "tools/call", "ping"])
        self.assertEqual(json.loads(requests[2][2])["params"],
                         {"name": "browser_tabs", "arguments": {"action": "list"}})
        self.assertNotIn("id", json.loads(requests[1][2]))
        for req in wire.request.call_args_list[1:]:
            headers = req.args[3] if len(req.args) > 3 else req.kwargs["headers"]
            self.assertEqual(headers["Mcp-Session-Id"], "test-session")
            self.assertEqual(headers["MCP-Protocol-Version"], "2025-03-26")
        self.assertEqual(requests[-1][:2], ("DELETE", "/mcp"))

    @patch("keeper.http.client.HTTPConnection")
    def test_failed_browser_attach_is_not_treated_as_success(self, connection):
        connection.return_value.getresponse.return_value = Response(
            body=b'{"id":1,"result":{"isError":true,"content":[]}}')
        with self.assertRaises(RuntimeError):
            Session("172.17.0.1").retain_browser()
