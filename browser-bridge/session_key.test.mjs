import test from "node:test"
import assert from "node:assert/strict"
import { sessionKey } from "./session_key.mjs"

test("sessionKey isolates principals within one task/session", () => {
  const a = sessionKey("t1", "s1", "principal-a")
  const b = sessionKey("t1", "s1", "principal-b")
  assert.notEqual(a, b)
  assert.equal(a, "t1:s1:principal-a")
  assert.equal(b, "t1:s1:principal-b")
  assert.equal(sessionKey("t1", "s1", ""), "t1:s1:default")
  assert.equal(sessionKey("t1", "s1", null), "t1:s1:default")
})
