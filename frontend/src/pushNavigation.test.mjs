import {readFileSync} from "node:fs";
import vm from "node:vm";
import test from "node:test";
import assert from "node:assert/strict";

const script = readFileSync(new URL("../../internal/http/web/push-sw.js", import.meta.url), "utf8");
const origin = "https://cleanops.example";
const target = `${origin}/worker?task=123`;

function notificationClick(clients, url = target) {
  const handlers = {};
  const self = {clients, location: {origin}, addEventListener: (name, handler) => {handlers[name] = handler;}};
  vm.runInNewContext(script, {self, URL});
  let work, closed = false;
  handlers.notificationclick({notification: {data: {url}, close: () => {closed = true;}}, waitUntil: promise => {work = promise;}});
  assert.equal(closed, true);
  return work;
}

test("notification focuses existing app before waiting for navigation", async () => {
  const calls = [];
  let finishNavigation;
  const client = {url: `${origin}/worker`, focus: async () => {calls.push("focus"); return client;},
    navigate: url => {assert.equal(url, target); calls.push("navigate"); return new Promise(resolve => {finishNavigation = resolve;});}};
  const work = notificationClick({matchAll: async () => [client], openWindow: () => assert.fail("duplicate window")});
  await new Promise(resolve => setImmediate(resolve));
  assert.deepEqual(calls, ["focus", "navigate"]);
  finishNavigation(client);
  await work;
});

for (const failure of ["discarded window", "navigation rejected", "navigation returned null", "listing failed", "no window"]) {
  test(`notification opens and focuses the app: ${failure}`, async () => {
    const calls = [];
    const client = {url: `${origin}/worker`, focus: async () => {
      if (failure === "discarded window") throw new Error("closed");
      return client;
    }, navigate: async () => {if (failure === "navigation returned null") return null; throw new Error("navigation failed");}};
    await notificationClick({matchAll: async () => {
      if (failure === "listing failed") throw new Error("unavailable");
      return failure === "no window" ? [] : [client];
    }, openWindow: async url => {calls.push(url); return {focus: async () => {calls.push("focused");}};}});
    assert.deepEqual(calls, [target, "focused"]);
  });
}

test("notification never opens an external destination", async () => {
  let opened;
  await notificationClick({matchAll: async () => [], openWindow: async url => {opened = url; return null;}}, "https://elsewhere.example/worker");
  assert.equal(opened, `${origin}/worker`);
});
