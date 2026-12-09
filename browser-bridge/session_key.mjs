export function sessionKey(taskId, sessionId, principalId) {
  return String(taskId || "") + ":" + String(sessionId || "") + ":" + (principalId ? String(principalId) : "default")
}
