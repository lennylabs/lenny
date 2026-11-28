# SPDX-License-Identifier: MIT

"""The section 7.1 upload token that a client generates for a session.

The client generates the upload token, sends its SHA-256 digest as
``uploadTokenDigest`` when it creates the session, and presents the
token in the ``X-Lenny-Upload-Token`` header of the uploads and the
finalize. No gateway response carries the token.
"""

from __future__ import annotations

import base64
import hashlib
import hmac
import secrets

#: The shortest seed :func:`derive_upload_secret` accepts, in bytes.
MIN_UPLOAD_SECRET_SEED_BYTES = 32

_INFO_PREFIX = b"lenny/upload-secret/v1"
_SECRET_BYTES = 32


def _encode(raw: bytes) -> str:
    return base64.urlsafe_b64encode(raw).rstrip(b"=").decode("ascii")


def new_upload_secret() -> str:
    """Return a random upload token.

    The token is 32 bytes from :func:`secrets.token_bytes`, encoded as
    base64url without padding, 43 characters.
    """
    return _encode(secrets.token_bytes(_SECRET_BYTES))


def derive_upload_secret(seed: bytes, idempotency_key: str) -> str:
    """Return the upload token derived from ``seed`` and an idempotency key.

    The token is the base64url encoding, without padding, of the 32-byte
    HKDF-SHA256 (RFC 5869) output with ``seed`` as the input keying
    material, no salt, and as info the bytes of
    ``lenny/upload-secret/v1``, one zero byte, and the UTF-8 idempotency
    key. A retry with the same seed and key derives the same token.

    :raises ValueError: when ``seed`` is shorter than
        :data:`MIN_UPLOAD_SECRET_SEED_BYTES` or the key is empty.
    """
    if len(seed) < MIN_UPLOAD_SECRET_SEED_BYTES:
        raise ValueError(
            "lenny: upload secret seed is %d bytes, want at least %d"
            % (len(seed), MIN_UPLOAD_SECRET_SEED_BYTES)
        )
    if not idempotency_key:
        raise ValueError("lenny: an upload secret seed requires an idempotency key")
    info = _INFO_PREFIX + b"\x00" + idempotency_key.encode("utf-8")
    # RFC 5869: an absent salt is a string of HashLen zero bytes. One
    # expand block yields the 32 bytes SHA-256 produces.
    prk = hmac.new(b"\x00" * hashlib.sha256().digest_size, bytes(seed), hashlib.sha256).digest()
    okm = hmac.new(prk, info + b"\x01", hashlib.sha256).digest()
    return _encode(okm[:_SECRET_BYTES])


def upload_token_digest(secret: str) -> str:
    """Return the lowercase hexadecimal SHA-256 of an upload token."""
    return hashlib.sha256(secret.encode("ascii")).hexdigest()
