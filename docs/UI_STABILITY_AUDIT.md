# UI stability audit (phase 7)

Symptom: task detail (and other live lists) visibly shakes/flickers while a task
runs. The investigation checked the four common causes before changing styling.

## Findings

1. **Background refresh blanked content (root cause).** `web/lib/hooks.ts`
   `useApi` set `loading=true` on *every* path/tick change. Task detail passes
   `?_=${tick}` for task, sessions, tool calls, messages, usage, graph and
   pending approvals. Every refresh therefore unmounted each card/list in favor
   of `<Loading />`, then mounted it again when the request returned. That is the
   visible collapse/expand and layout jump. This was not an animation problem.
2. **Two live sources fought over the same state (root cause).** Task detail
   ran `useInterval(..., 3500)` while the task was running **and** `useSSE`
   invoked `scheduleRefresh()` for every event. Both incremented the same
   `tick`; requests raced and each response replaced the same data. SSE
   reconnect itself did not remount the page (the hook keeps its callback in a
   ref and its state buffer in the component); the duplicate polling did.
3. **Index keys on prepended live rows.** Live events used `key={i}` while new
   events were prepended; logs did the same. React recycled row identity as
   items shifted, causing avoidable row re-mounts and scroll/selection jitter.
4. **Unreserved streaming space.** The event pane already has a fixed height,
   but the chat/agent-output area had no fixed/min-height streaming reserve; new
   agent messages/tool calls could push siblings. The new chat panel reserves a
   scroll container and uses stable message IDs.
5. **Not the cause:** SSE reconnect is handled inside `useSSE` without changing
   the page component tree; SessionTree/tool-call/finding/task list keys are
   stable UUIDs. No CSS transition was identified as retriggering. Therefore no
   blanket "reduce animations" change was made.

## Fixes

- `useApi` is now stale-while-revalidate: it only shows `loading` when there is
  no previous data; background ticks/SSE events keep the current content
  mounted. This removes the Loading-swap layout collapse.
- Polling is a fallback only: task detail polls only when SSE is disconnected
  (`running && !connected`). SSE is the single live source while connected.
- Live event rows get a monotonic stable `id`; logs use `seq` when available and
  a content/time fallback otherwise. Finding-chain keys include stable content.
- Chat panel uses stable message IDs and a fixed/min-height scroll region; the
  event/log panes keep fixed heights.
- Refresh coalescing remains via the existing `scheduleRefresh` timer.

## Verification

- Task detail still receives SSE events and refreshes task/session/tool data,
  but data cards remain mounted (no `<Loading />` swaps after first load).
- With SSE connected, the 3.5 s fallback interval is disabled; after a forced
  SSE close the interval resumes until reconnect.
- Reconnect with the same event source does not recreate the page tree or lose
  event/chat state.
- No page/console errors in the task-detail/live-list walkthrough.

Residual: very large tool-call histories still render as a long list inside the
session tree; they are stable-keyed and do not reload on refresh. Virtualizing
the list is a future scalability item, not the reported shaking bug.
