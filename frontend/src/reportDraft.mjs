const lifetime = 24 * 60 * 60 * 1000;
const keyPattern = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i;
const storageKey = action => `cleanops.report.v1:${action}`;

export function loadDraft(storage, form, now = Date.now()) {
  try {
    const raw = JSON.parse(storage.getItem(storageKey(form.action)));
    if (!raw || !Number.isFinite(raw.savedAt) || now - raw.savedAt > lifetime || raw.savedAt > now ||
      typeof raw.comment !== "string" || Array.from(raw.comment).length > form.maxComment ||
      typeof raw.problem !== "string" || raw.problem && !form.problems.some(p => p.value === raw.problem) ||
      !keyPattern.test(raw.key)) return null;
    if (raw.pending !== null) {
      const expected = JSON.stringify({...raw.problem && {problem_type: raw.problem}, ...raw.comment && {comment: raw.comment}});
      if (raw.pending !== expected) return null;
    }
    return raw;
  } catch {return null;}
}
export function saveDraft(storage, action, draft, now = Date.now()) {
  try {storage.setItem(storageKey(action), JSON.stringify({...draft, savedAt: now})); return true;}
  catch {return false;}
}
export function clearDraft(storage, action) {
  try {storage.removeItem(storageKey(action));} catch {}
}
export function retryDelay(value, now = Date.now()) {
  if (!value) return 0;
  const seconds = Number(value);
  return Math.min(3600, Math.max(0, Math.ceil(Number.isFinite(seconds) ? seconds : (Date.parse(value) - now) / 1000))) || 0;
}
export function browserStorage() {
  try {return window.sessionStorage;} catch {return null;}
}

export async function sendReport(action, key, body, fetcher = fetch, timeoutMs = 15000) {
  const controller = new AbortController();
  const timeout = setTimeout(() => controller.abort(), timeoutMs);
  try {
    return await fetcher(action, {
      method: "POST",
      headers: {"Content-Type": "application/json", "Idempotency-Key": key},
      body,
      signal: controller.signal,
    });
  } finally {clearTimeout(timeout);}
}
