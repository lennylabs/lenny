// SPDX-License-Identifier: MIT

import { createHash, hkdfSync, webcrypto } from 'node:crypto';

/**
 * The §7.1 upload token that a client generates for a session. The
 * client sends the token's SHA-256 digest as `uploadTokenDigest` when it
 * creates the session and presents the token in the X-Lenny-Upload-Token
 * header of the uploads and the finalize. No gateway response carries the
 * token.
 */

/** The shortest seed {@link deriveUploadSecret} accepts, in bytes. */
export const MIN_UPLOAD_SECRET_SEED_BYTES = 32;

const infoPrefix = 'lenny/upload-secret/v1';
const secretBytes = 32;

function encode(raw: Uint8Array): string {
  return Buffer.from(raw).toString('base64url');
}

/**
 * newUploadSecret returns a random upload token: 32 bytes from
 * crypto.getRandomValues, encoded as base64url without padding, 43
 * characters.
 */
export function newUploadSecret(): string {
  const raw = new Uint8Array(secretBytes);
  webcrypto.getRandomValues(raw);
  return encode(raw);
}

/**
 * deriveUploadSecret returns the upload token derived from seed and an
 * idempotency key: the base64url encoding, without padding, of the
 * 32-byte HKDF-SHA256 (RFC 5869) output with seed as the input keying
 * material, no salt, and as info the UTF-8 bytes of
 * `lenny/upload-secret/v1`, one zero byte, and the UTF-8 idempotency key.
 * A retry with the same seed and key derives the same token. It throws
 * for a seed shorter than {@link MIN_UPLOAD_SECRET_SEED_BYTES} and for an
 * empty key.
 */
export function deriveUploadSecret(seed: Uint8Array, idempotencyKey: string): string {
  if (seed.length < MIN_UPLOAD_SECRET_SEED_BYTES) {
    throw new Error(
      `lenny: upload secret seed is ${seed.length} bytes, want at least ${MIN_UPLOAD_SECRET_SEED_BYTES}`,
    );
  }
  if (!idempotencyKey) {
    throw new Error('lenny: an upload secret seed requires an idempotency key');
  }
  const info = Buffer.concat([
    Buffer.from(infoPrefix, 'utf8'),
    Buffer.from([0]),
    Buffer.from(idempotencyKey, 'utf8'),
  ]);
  // An empty salt is the RFC 5869 default of HashLen zero bytes.
  const okm = hkdfSync('sha256', seed, new Uint8Array(0), info, secretBytes);
  return encode(new Uint8Array(okm));
}

/** uploadTokenDigest returns the lowercase hexadecimal SHA-256 of an upload token. */
export function uploadTokenDigest(secret: string): string {
  return createHash('sha256').update(secret, 'ascii').digest('hex');
}
