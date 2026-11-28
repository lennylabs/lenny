// SPDX-License-Identifier: MIT

// Unit tests for the §7.1 upload token the client generates: the seeded
// derivation against the shared reference vector in
// sdks/client/testdata/upload-secret-v1.json, the format of a random
// token, the refusals of a bad seed, and that createSession sends the
// digest and keeps the token.
//
// spec: §7.1 (Normal Flow)

import assert from 'node:assert/strict';
import { createHash } from 'node:crypto';
import { readFileSync } from 'node:fs';
import { createServer } from 'node:http';
import test from 'node:test';

import {
  deriveUploadSecret,
  newClient,
  newUploadSecret,
  uploadTokenDigest,
} from '../dist/esm/index.js';

const vector = JSON.parse(
  readFileSync(new URL('../../testdata/upload-secret-v1.json', import.meta.url), 'utf8'),
);
const seed = Uint8Array.from(Buffer.from(vector.seedHex, 'hex'));
const tokenPattern = /^[A-Za-z0-9_-]{43}$/;

// startServer records each create body and answers 201 with a session.
function startServer() {
  const bodies = [];
  return new Promise((resolve) => {
    const server = createServer((req, res) => {
      let raw = '';
      req.on('data', (c) => (raw += c));
      req.on('end', () => {
        bodies.push(JSON.parse(raw || '{}'));
        res.statusCode = 201;
        res.setHeader('Content-Type', 'application/json');
        res.end(JSON.stringify({ id: 'sess_1', state: 'created', uploadToken: 'server-value' }));
      });
    });
    server.listen(0, '127.0.0.1', () => {
      const { port } = server.address();
      resolve({ url: `http://127.0.0.1:${port}`, bodies, close: () => new Promise((r) => server.close(r)) });
    });
  });
}

test('deriveUploadSecret matches the reference vector', () => {
  const secret = deriveUploadSecret(seed, vector.idempotencyKey);
  assert.equal(secret, vector.uploadSecret);
  assert.equal(uploadTokenDigest(secret), vector.uploadTokenDigest);
});

test('newUploadSecret draws 43 base64url characters', () => {
  const a = newUploadSecret();
  const b = newUploadSecret();
  assert.match(a, tokenPattern);
  assert.notEqual(a, b);
  assert.equal(uploadTokenDigest(a), createHash('sha256').update(a).digest('hex'));
});

test('deriveUploadSecret refuses a short seed and a missing key', () => {
  assert.throws(() => deriveUploadSecret(new Uint8Array(31), 'k1'));
  assert.throws(() => deriveUploadSecret(new Uint8Array(32), ''));
});

test('createSession sends the digest and keeps the secret', async () => {
  const srv = await startServer();
  try {
    const res = await newClient(srv.url).createSession({ runtimeRef: 'echo' });
    assert.match(res.uploadSecret, tokenPattern);
    assert.equal(srv.bodies[0].uploadTokenDigest, uploadTokenDigest(res.uploadSecret));
    assert.equal(res.uploadToken, 'server-value', 'the wire field passes through untyped');
  } finally {
    await srv.close();
  }
});

test('createSession with a seed derives the reference vector', async () => {
  const srv = await startServer();
  try {
    const res = await newClient(srv.url).createSession(
      { runtimeRef: 'echo' },
      { idempotencyKey: vector.idempotencyKey, uploadSecretSeed: seed },
    );
    assert.equal(res.uploadSecret, vector.uploadSecret);
    assert.equal(srv.bodies[0].uploadTokenDigest, vector.uploadTokenDigest);
  } finally {
    await srv.close();
  }
});

test('createSession refuses a bad seed before any request', async () => {
  const srv = await startServer();
  try {
    const client = newClient(srv.url);
    await assert.rejects(
      client.createSession({ runtimeRef: 'echo' }, { idempotencyKey: 'k1', uploadSecretSeed: new Uint8Array(8) }),
    );
    await assert.rejects(client.createSession({ runtimeRef: 'echo' }, { uploadSecretSeed: new Uint8Array(32) }));
    assert.equal(srv.bodies.length, 0);
  } finally {
    await srv.close();
  }
});
