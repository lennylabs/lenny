# SPDX-License-Identifier: MIT

"""Unit tests for the section 7.1 upload token the client generates.

They check the seeded derivation against the shared reference vector in
``sdks/client/testdata/upload-secret-v1.json``, the format of a random
token, the refusals of a bad seed, and that ``create_session`` sends the
digest and keeps the token. Run with ``python3 -m unittest discover -s
tests`` from ``sdks/client/python``.
"""

from __future__ import annotations

import hashlib
import http.server
import json
import pathlib
import re
import threading
import unittest

import lenny

_FIXTURE = (
    pathlib.Path(__file__).resolve().parents[2] / "testdata" / "upload-secret-v1.json"
)
_TOKEN = re.compile(r"^[A-Za-z0-9_-]{43}$")


def _vector() -> dict:
    return json.loads(_FIXTURE.read_text(encoding="utf-8"))


class _CreateHandler(http.server.BaseHTTPRequestHandler):
    """Records each create body and answers 201 with a session."""

    def do_POST(self) -> None:  # noqa: N802 - stdlib handler name
        length = int(self.headers.get("Content-Length", "0"))
        body = json.loads(self.rfile.read(length) or b"{}")
        with self.server.lock:  # type: ignore[attr-defined]
            self.server.bodies.append(body)  # type: ignore[attr-defined]
        reply = json.dumps(
            {"id": "sess_1", "state": "created", "uploadToken": "server-value"}
        ).encode("utf-8")
        self.send_response(201)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(reply)))
        self.end_headers()
        self.wfile.write(reply)

    def log_message(self, *_args: object) -> None:
        return


def _serve() -> http.server.HTTPServer:
    server = http.server.HTTPServer(("127.0.0.1", 0), _CreateHandler)
    server.lock = threading.Lock()  # type: ignore[attr-defined]
    server.bodies = []  # type: ignore[attr-defined]
    threading.Thread(target=server.serve_forever, daemon=True).start()
    return server


class UploadSecretTest(unittest.TestCase):
    """spec: section 7.1 (Normal Flow)."""

    def test_derivation_matches_reference_vector(self) -> None:
        v = _vector()
        secret = lenny.derive_upload_secret(
            bytes.fromhex(v["seedHex"]), v["idempotencyKey"]
        )
        self.assertEqual(secret, v["uploadSecret"])
        self.assertEqual(lenny.upload_token_digest(secret), v["uploadTokenDigest"])

    def test_random_secret_format(self) -> None:
        a = lenny.new_upload_secret()
        b = lenny.new_upload_secret()
        self.assertRegex(a, _TOKEN)
        self.assertNotEqual(a, b)
        self.assertEqual(
            lenny.upload_token_digest(a), hashlib.sha256(a.encode()).hexdigest()
        )

    def test_bad_seed_is_refused(self) -> None:
        with self.assertRaises(ValueError):
            lenny.derive_upload_secret(bytes(31), "k1")
        with self.assertRaises(ValueError):
            lenny.derive_upload_secret(bytes(32), "")

    def test_create_sends_digest_and_keeps_secret(self) -> None:
        server = _serve()
        self.addCleanup(server.server_close)
        self.addCleanup(server.shutdown)
        client = lenny.Client("http://127.0.0.1:%d" % server.server_address[1])
        result = client.create_session(lenny.CreateSessionRequest(runtime_ref="echo"))
        self.assertRegex(result.upload_secret, _TOKEN)
        self.assertEqual(
            server.bodies[0]["uploadTokenDigest"],
            lenny.upload_token_digest(result.upload_secret),
        )
        self.assertNotIn("upload_token", vars(result))

    def test_seeded_create_derives_the_vector(self) -> None:
        v = _vector()
        server = _serve()
        self.addCleanup(server.server_close)
        self.addCleanup(server.shutdown)
        client = lenny.Client("http://127.0.0.1:%d" % server.server_address[1])
        options = lenny.RequestOptions(
            idempotency_key=v["idempotencyKey"],
            upload_secret_seed=bytes.fromhex(v["seedHex"]),
        )
        result = client.create_session(
            lenny.CreateSessionRequest(runtime_ref="echo"), options
        )
        self.assertEqual(result.upload_secret, v["uploadSecret"])
        self.assertEqual(server.bodies[0]["uploadTokenDigest"], v["uploadTokenDigest"])

    def test_create_refuses_bad_seed_before_any_request(self) -> None:
        server = _serve()
        self.addCleanup(server.server_close)
        self.addCleanup(server.shutdown)
        client = lenny.Client("http://127.0.0.1:%d" % server.server_address[1])
        req = lenny.CreateSessionRequest(runtime_ref="echo")
        with self.assertRaises(ValueError):
            client.create_session(
                req, lenny.RequestOptions(idempotency_key="k1", upload_secret_seed=bytes(8))
            )
        with self.assertRaises(ValueError):
            client.create_session(req, lenny.RequestOptions(upload_secret_seed=bytes(32)))
        self.assertEqual(server.bodies, [])


if __name__ == "__main__":
    unittest.main()
