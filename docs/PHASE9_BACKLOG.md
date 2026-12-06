# Phase 9 backlog

Confirmed deferred items from Phase 8b. Not part of the 2.1.0 release.

- katana, OpenAPI/Swagger, GraphQL introspection and JS/subjs/xnLinkFinder
  endpoint adapters (httpx + nuclei already shipped).
- Verifier UI inline rendering of per-attempt session/gate/evidence decisions.
- Persistent HAR/WebSocket traffic store and traffic-detail UI; current HAR is
  bridge-session only. Shell/CLI traffic remains explicitly out of capture.
- P1/P2 research: skills + h1.db retrieval, report v2 (CVSS/VRT/cURL/PDF),
  feedback-loop mutation, evaluation harness.
- Full fresh-opencode verifier session execution (current hardening creates
  fresh worker sessions and enforces the gate; opencode execution can be
  consolidated with the retester runner later).
- Multipart/file-upload, deeper browser interactions, OOB/interactsh — deferred
  beyond Phase 9 unless re-scoped.
