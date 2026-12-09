import test from "node:test"
import assert from "node:assert/strict"
import { readFile } from "node:fs/promises"
import { fileURLToPath } from "node:url"
import { dirname, join } from "node:path"

const here = dirname(fileURLToPath(import.meta.url))

test("browser bridge enforces scope on WebSocketRoute before connecting", async () => {
  const src = await readFile(join(here, "server.js"), "utf8")
  assert.match(src, /routeWebSocket\s*\(/)
  assert.match(src, /browserScopeCheck\(s, url, "websocket", "GET", "websocket"\)/)
  assert.match(src, /connectToServer\(\)/)
  assert.match(src, /code:\s*1008,\s*reason:\s*"scope"/)
})
