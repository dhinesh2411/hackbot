# Verifier transport and replay

`POST /api/findings/{id}/verify` reproduces the stored evidence twice and
requires a 2-of-2 match. The verifier supports:

- plain `http://` and `https://`
- malformed traversal URLs that `net/url` rejects (raw HTTP/1.1 writer)
- private CAs and mTLS client certificates
- exact string bodies
- binary bodies via `body_b64`
- multipart form-data with small file contents stored in evidence
- response content-type-aware normalized comparison
- finding status transition to `verified` on success

## mTLS / private CA

Set these in the Hackbot environment:

```env
HACKBOT_VERIFIER_TLS_CERT=/path/to/client.pem
HACKBOT_VERIFIER_TLS_KEY=/path/to/client-key.pem
HACKBOT_VERIFIER_TLS_CA=/path/to/private-ca.pem
```

For lab-only self-signed server certificates:

```env
HACKBOT_VERIFIER_TLS_INSECURE=1
```

These apply to both the normal verifier client and the raw HTTP/1.1 fallback.

## Multipart

The `hackbot_http_request` tool stores multipart field metadata and, for small
files (total <= 1.2 MiB), the base64 file contents in evidence. The verifier
rebuilds a fresh multipart body with a new boundary.

Files above the evidence cap are reported as **not replayable** rather than
being replayed as empty files.

## Binary bodies

Use `body_b64` on `hackbot_http_request`:

```json
{
  "method": "POST",
  "url": "https://target.example/upload",
  "headers": {"Content-Type": "application/octet-stream"},
  "body_b64": "AAECAwQ="
}
```

The verifier decodes the same bytes for replay.

## Status

When both attempts match:

- `verification_status` becomes `eligible`
- `verification_reason` reports `2-of-2 baseline matches (...)`
- the finding status becomes `verified` if it was `unverified`
- the UI shows a green **2-of-2 verified** badge

A later failed verification does not automatically downgrade a previously
verified finding; the attempt history remains available.
