import { test, expect } from "@playwright/test";
test("member can inspect their ledger and navigate the console on desktop and mobile", async ({
  page,
  request,
}) => {
  const auth = { Authorization: "Bearer " + process.env.SOCPOOL_TOKEN_B! };
  const expResponse = await request.post("/api/v1/experiments", {
    headers: auth,
    data: { name: "Browser workflow validation" },
  });
  expect(expResponse.ok()).toBeTruthy();
  const experiment = await expResponse.json();
  const runResponse = await request.post(
    `/api/v1/experiments/${experiment.id}/runs`,
    {
      headers: auth,
      data: { mode: "throughput", manifest: { fixture: "browser-workflow" } },
    },
  );
  expect(runResponse.ok()).toBeTruthy();
  const run = await runResponse.json();
  const inference = await request.post("/v1/chat/completions", {
    headers: { ...auth, "X-Run-ID": run.id },
    data: { model: "mock-chat", messages: [{ role: "user", content: "2+2?" }] },
  });
  expect(inference.ok()).toBeTruthy();
  const errors: string[] = [];
  page.on("pageerror", (e) => errors.push(e.message));
  await page.goto("/");
  await expect(page.getByRole("form", { name: "Sign in" })).toBeVisible();
  const scene = page.locator(".duck-scene canvas");
  await expect(scene).toHaveAttribute("data-pose", /./, { timeout: 10000 });
  await page.screenshot({ path: "../artifacts/login-desktop.png" });
  await page.getByLabel("Original token").fill(process.env.SOCPOOL_TOKEN_B!);
  await page.getByLabel("Shared password").fill("incorrect");
  await page.getByRole("button", { name: "Sign in" }).click();
  await expect(scene).toHaveAttribute("data-reaction", "rejected");
  await expect(page.getByRole("alert")).toHaveText(
    "Invalid token or access password",
  );
  await page
    .getByLabel("Shared password")
    .fill(process.env.SOCPOOL_ACCESS_PASSWORD!);
  await page.getByRole("button", { name: "Sign in" }).click();
  await expect(scene).toHaveAttribute("data-reaction", "success");
  await expect(
    page.getByRole("heading", { name: "Workspace overview" }),
  ).toBeVisible();
  await expect(
    page.getByRole("heading", { name: "Inference activity" }),
  ).toBeVisible();
  await page.screenshot({
    path: "../artifacts/console-desktop.png",
    fullPage: true,
    animations: "disabled",
  });
  await page.getByRole("link", { name: "Requests", exact: true }).click();
  await expect(
    page.getByRole("heading", { name: "Request activity" }),
  ).toBeVisible();
  const trace = page.getByRole("button", { name: /Open request/ }).first();
  if (await trace.count()) {
    await trace.click();
    await expect(
      page.getByRole("heading", { name: "Request trace" }),
    ).toBeVisible();
    await expect(
      page.getByRole("heading", { name: "Attempt ledger" }),
    ).toBeVisible();
    await page.getByRole("button", { name: "Close", exact: true }).click();
  }
  await page.getByRole("link", { name: "Resources", exact: true }).click();
  await expect(page.getByRole("heading", { name: "Resources" })).toBeVisible();
  await expect(
    page.getByRole("button", { name: "Register grant" }),
  ).toHaveCount(0);
  await page.getByRole("link", { name: "Experiments", exact: true }).click();
  await expect(
    page.getByRole("heading", { name: "Experiments" }),
  ).toBeVisible();
  const compareA = page.getByRole("button", { name: "A", exact: true }).first();
  await expect(compareA).toBeVisible();
  if (await compareA.count()) {
    await compareA.click();
    await page
      .getByLabel("Run latency metric")
      .first()
      .selectOption("queue_time_ms");
    await expect(
      page.getByText("Queue p95", { exact: true }).first(),
    ).toBeVisible();
    await expect(
      page.getByRole("heading", { name: "Run request ledger" }).first(),
    ).toBeVisible();
    await page.getByLabel("Run outcome").first().selectOption("failed");
    const download = page.waitForEvent("download");
    await page
      .getByRole("button", { name: "Export these filters" })
      .first()
      .click();
    expect((await download).suggestedFilename()).toContain("filtered.jsonl");
  }
  await page.getByRole("button", { name: "Submit batch", exact: true }).click();
  await expect(
    page.getByRole("heading", { name: "Submit batch" }),
  ).toBeVisible();
  await page.keyboard.press("Escape");
  await page.getByRole("link", { name: "Overview", exact: true }).click();
  await page.setViewportSize({ width: 390, height: 844 });
  await expect(
    page.getByRole("heading", { name: "Workspace overview" }),
  ).toBeVisible();
  await expect(
    page.getByRole("heading", { name: "Inference activity" }),
  ).toBeVisible();
  await page.screenshot({
    path: "../artifacts/console-mobile.png",
    fullPage: true,
    animations: "disabled",
  });
  expect(
    await page.evaluate(
      () => document.documentElement.scrollWidth <= window.innerWidth,
    ),
  ).toBeTruthy();
  await page.getByRole("button", { name: "Sign out" }).click();
  await expect(page.getByRole("form", { name: "Sign in" })).toBeVisible();
  await page.reload();
  await expect(page.getByLabel("Original token")).toHaveValue("");
  await expect(page.getByLabel("Shared password")).toHaveValue("");
  await page.screenshot({ path: "../artifacts/login-mobile.png" });
  expect(errors).toEqual([]);
});
