import {test} from "node:test";
import assert from "node:assert/strict";
import {loadDraft, saveDraft, clearDraft, retryDelay, sendReport} from "./reportDraft.mjs";
function memory() {const items = new Map(); return {getItem: k => items.get(k) || null, setItem: (k, v) => items.set(k, v), removeItem: k => items.delete(k)};}
const form = {action: "/api/v1/public/qr/test/reports", key: "01234567-1234-4123-8123-012345678901", maxComment: 200, problems: [{value: "WET_FLOOR"}]};
function draft(pending = null) {return {key: form.key, problem: "WET_FLOOR", comment: "Вода у входа", pending};}
const body = JSON.stringify({problem_type: "WET_FLOOR", comment: "Вода у входа"});

test("refresh restores fields and the exact uncertain request identity", () => {
  const storage = memory(), original = draft(body);
  assert.equal(saveDraft(storage, form.action, original, 1000), true);
  const reloaded = loadDraft(storage, {...form, key: "11111111-1234-4123-8123-012345678901"}, 1500);
  assert.equal(reloaded.key, original.key);
  assert.equal(reloaded.pending, body);
  assert.equal(reloaded.comment, original.comment);
  assert.equal(reloaded.problem, original.problem);
});
test("drafts belong only to their QR URL and clear after confirmation", () => {
  const storage = memory(); saveDraft(storage, form.action, draft(), 1000);
  assert.equal(loadDraft(storage, {...form, action: "/other-room"}, 1500), null);
  clearDraft(storage, form.action);
  assert.equal(loadDraft(storage, form, 1500), null);
});
test("invalid, expired and mismatching pending drafts cannot be replayed", () => {
  const storage = memory();
  for (const invalid of [{...draft(), key: "invalid"}, {...draft(), problem: "invalid"}, {...draft(), comment: "a".repeat(201)}, {...draft(), pending: "{}"}]) {
    saveDraft(storage, form.action, invalid, 1000); assert.equal(loadDraft(storage, form, 1500), null);
  }
  saveDraft(storage, form.action, draft(), 1000);
  assert.equal(loadDraft(storage, form, 1000 + 86400001), null);
  assert.equal(loadDraft(storage, form, 500), null);
  storage.setItem("cleanops.report.v1:" + form.action, "malformed JSON");
  assert.equal(loadDraft(storage, form), null);
});
test("200 unicode code points restore without truncating emoji", () => {
  const storage = memory();saveDraft(storage, form.action, {...draft(), comment: "😀".repeat(200)}, 1000);
  assert.equal(Array.from(loadDraft(storage, form, 1500).comment).length, 200);
});
test("disabled browser storage does not prevent form use", () => {
  const denied = {getItem() {throw Error("denied");}, setItem() {throw Error("denied");}, removeItem() {throw Error("denied");}};
  for (const storage of [null, denied]) {
    assert.equal(loadDraft(storage, form), null);
    assert.equal(saveDraft(storage, form.action, draft()), false);
    assert.doesNotThrow(() => clearDraft(storage, form.action));
  }
});
test("Retry-After supports seconds and HTTP dates without infinite timers", () => {
  assert.equal(retryDelay("5"), 5);
  assert.equal(retryDelay("Mon, 07 Dec 2026 10:00:05 GMT", Date.parse("2026-12-07T10:00:00Z")), 5);
  for (const value of ["invalid", "-1", null, ""]) assert.equal(retryDelay(value), 0);
  assert.equal(retryDelay("999999"), 3600);
});
test("lost response retries the same body and key after refreshing", async () => {
  const storage = memory();saveDraft(storage, form.action, draft(body));
  const seen = [];
  const fetcher = async (url, options) => {
    seen.push({url, key: options.headers["Idempotency-Key"], body: options.body});
    if (seen.length === 1) throw new TypeError("connection lost after server committed");
    return {status: 200};
  };
  await assert.rejects(sendReport(form.action, form.key, body, fetcher), /connection lost/);
  const reloaded = loadDraft(storage, form);
  assert.equal((await sendReport(form.action, reloaded.key, reloaded.pending, fetcher)).status, 200);
  assert.deepEqual(seen[0], seen[1]);
});
test("an empty form still submits with one request and no required details", async () => {
  let requests = 0;
  const response = await sendReport(form.action, form.key, "{}", async (_, options) => {requests++; assert.equal(options.body, "{}"); return {status: 201};});
  assert.equal(requests, 1);assert.equal(response.status, 201);
});
test("a hung request is cancelled so the user can retry", async () => {
  const hanging = (_, {signal}) => new Promise((_, reject) => signal.addEventListener("abort", () => reject(new DOMException("Timed out", "AbortError"))));
  await assert.rejects(sendReport(form.action, form.key, body, hanging, 5), {name: "AbortError"});
});
