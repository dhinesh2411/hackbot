# Reporting, PoC, fix verification and learning memory

## TCS findings report

The report is an HTML document styled like a consulting findings report and
printed to PDF by the browser.

### Export

- **Engagement:** Engagements → selected engagement → **Findings Report PDF**
  (`/api/engagements/{id}/report.html?print=1`)
- **Task:** Task detail → **Report PDF (HTML)**
  (`/api/tasks/{id}/report.html?print=1`)
- **Finding:** Finding detail → **Finding PDF**
  (`/api/findings/{id}/report.html?print=1`)

The HTML opens with a **Print / Save as PDF** toolbar. Opening it with
`?print=1` triggers the print dialog automatically; choose **Save as PDF**.
Print CSS hides the toolbar and applies page breaks for findings.

### Interim / partial reports

Reports can be generated at any time, including while a task is still running
or after only part of the coverage matrix has been tested.

- A running/queued/paused task produces an **INTERIM REPORT** banner with the
  current task status, token/turn budget used, asset coverage, matrix tested
  percentage and finding count.
- A stopped/cancelled/failed task or a completed scan with less than full
  coverage produces a **PARTIAL COVERAGE REPORT**.
- A completed task with full coverage produces a **FINAL REPORT**.
- The banner and progress detail are included in the HTML print/PDF output.

No special flag is required; export the same report URL and the correct state
is detected automatically.

### Report structure

1. Cover — TCS logo, client/engagement name, title, date, project, version
2. Confidentiality statement
3. Disclaimer
4. Contact information
5. Assessment overview
6. Scope (allowed domains/CIDRs/ports/schemes/paths and deny rules)
7. Finding severity ratings (Critical/High/Medium/Low/Informational)
8. Risk factors (likelihood and impact)
9. Executive summary — severity counts, assets tested, coverage
10. Vulnerability summary and report card
11. Technical findings, each with:
    - Finding ID (`HB-001`), title, severity, verification badge
    - URL/endpoint, method, CVSS score/vector, CWE, VRT, ATT&CK
    - Description, impact
    - Annotated PoC screenshot (when screenshot evidence exists)
    - Human-readable steps to reproduce
    - Generated `curl` reproduction command
    - Evidence status code and SHA-256
    - Remediation/fixing (finding field, PoC field or class-based default)
    - References

The TCS logo is embedded in the Go binary (`internal/httpapi/assets/tcs-logo.png`)
and appears on the cover, section headings and footer. The report uses **TCS**
branding; no TCMS text is generated.

## Annotated PoC screenshots

The Playwright browser tool stores `screenshot` actions as `SCREENSHOT`
evidence. In the Evidence viewer:

1. Open the screenshot evidence.
2. Type an optional label and choose a color.
3. Drag a box on the screenshot.
4. Click **Save annotations**.

Annotations are normalized `{x,y,w,h,label,color}` coordinates stored in
`evidence.annotations` (migration 0030). The report renders them over the
screenshot; the same annotations are preserved in print output.

If a finding's evidence is a normal HTTP request, the report also looks for a
screenshot evidence in the same task whose URL matches the finding endpoint or
path.

## Human-readable PoC

`GET /api/findings/{id}/poc` returns:

```json
{
  "url": "https://app.example.com/api/users?id=1",
  "method": "GET",
  "cvss": "7.5",
  "steps": ["Send the request with a victim id.", "Observe the returned email."],
  "curl": "curl -sS -X GET 'https://app.example.com/api/users?id=1' ...",
  "remediation": "Enforce object ownership checks server-side."
}
```

The finding detail page shows these steps and the curl command, with a copy
button. Raw PoC JSON remains available behind a disclosure.

### curl generation

The curl command is generated from the stored evidence request:

- method and URL
- request headers (excluding Host/Content-Length)
- string body via `--data-binary`
- binary body via `payload.bin` (`body_b64`)
- multipart fields/files via `-F`

## One-click fix verification (retest + bypass)

The finding action is **Verify Fix (retest + bypass)**. The verifier session
runs:

1. **Normal retest** — replay the original stored proof.
2. **Fix-bypass checks** — if the original is blocked, try reasonable bypass
   variants for the class:
   - IDOR/BFLA/auth: alternate IDs, methods, headers, case, trailing slash
   - SQLi: quote/encoding variants, comments, JSON, alternate parameters
   - XSS: tags/events/encoding/context
   - command injection/path traversal: encoding, separators, alternate paths
   - upload: double extension, content-type, filename tricks
   - SSRF: alternate IP encodings, redirects, schemes

Verdicts:

| Verdict | Meaning | Finding transition |
|---|---|---|
| `fixed` | Normal and bypass checks do not reproduce | `verified_fixed` |
| `still_reproducible` | Original proof still works | `reopened` |
| `bypass_found` | Original blocked, bypass still reproduces | `reopened` |
| `cannot_confirm` | Ambiguous or unreachable | unchanged |

Every request still passes the scope/approval gate.

## Engagement learning memory

Migration 0031 adds `engagement_memories`. Memory is engagement-scoped so
client data does not leak between engagements.

Automatic entries:

- Every new finding leaves a compact lesson: severity, title, endpoint/path,
  vulnerability class, CVSS.
- Every fix-verification result leaves `verdict` and notes.

Manual entries:

- Engagements → **Learning memory** → enter a title/note → **Remember**.
- API: `GET/POST /api/engagements/{id}/memories`.

The planner receives the most recent 20 memories on every round as
**Prior engagement memory** hints. They are hints, not proof; the planner must
still validate against the current target and scope.
