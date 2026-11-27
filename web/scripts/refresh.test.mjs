import test from "node:test";
import assert from "node:assert/strict";
import { setImmediate as tick } from "node:timers/promises";
import { RefreshQueue } from "../src/refresh.ts";

test("frequent change events allow the first slow result and one trailing read", async () => {
  const reads = [];
  const results = [];
  const queue = new RefreshQueue(async (signal) => {
    const value = await new Promise((resolve) =>
      reads.push({ signal, resolve }),
    );
    if (!signal.aborted) results.push(value);
  });
  queue.refresh();
  for (let n = 0; n < 8; n++) queue.refresh();
  assert.equal(reads.length, 1);
  assert.equal(reads[0].signal.aborted, false);
  reads[0].resolve("initial");
  await tick();
  assert.deepEqual(results, ["initial"]);
  assert.equal(reads.length, 2);
  reads[1].resolve("latest");
  await tick();
  assert.deepEqual(results, ["initial", "latest"]);
  assert.equal(reads.length, 2);
  queue.dispose();
});

test("switching queries aborts the old request and discards pending refreshes", async () => {
  const reads = [];
  const queue = new RefreshQueue(
    async (signal) => new Promise((resolve) => reads.push({ signal, resolve })),
  );
  queue.refresh();
  queue.refresh();
  queue.dispose();
  reads[0].resolve();
  await tick();
  assert.equal(reads[0].signal.aborted, true);
  assert.equal(reads.length, 1);
});

test("manual refresh can skip cooldown and disposal cancels a queued timer", async () => {
  let calls = 0;
  const queue = new RefreshQueue(async () => {
    calls++;
  }, 30000);
  queue.refresh();
  await tick();
  queue.refresh();
  queue.refresh();
  assert.equal(calls, 1);
  queue.refresh(true);
  assert.equal(calls, 2);
  await tick();
  queue.refresh();
  queue.dispose();
  queue.refresh(true);
  assert.equal(calls, 2);
});
