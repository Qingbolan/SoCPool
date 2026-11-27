import { test, expect } from "@playwright/test";

test("administrator can inspect resource controls and revoke a newly issued token", async ({
  page,
  request,
}) => {
  await page.goto("/");
  await page.getByLabel("Original token").fill(process.env.SOCPOOL_TOKEN_A!);
  await page
    .getByLabel("Shared password")
    .fill(process.env.SOCPOOL_ACCESS_PASSWORD!);
  await page.getByRole("button", { name: "Sign in" }).click();
  await expect(
    page.getByRole("heading", { name: "Workspace overview" }),
  ).toBeVisible();
  await page.getByRole("link", { name: "Resources", exact: true }).click();
  await page
    .getByRole("button", { name: "Register grant", exact: true })
    .click();
  await expect(
    page.getByRole("heading", { name: "Register authorized resource" }),
  ).toBeVisible();
  await page.getByRole("button", { name: "Close", exact: true }).click();
  await page
    .getByRole("button", { name: "Edit authorization" })
    .first()
    .click();
  await expect(
    page.getByRole("heading", { name: "Edit authorized resource" }),
  ).toBeVisible();
  await page.getByRole("button", { name: "Close", exact: true }).click();
  await page
    .getByRole("button", { name: "Edit limits", exact: true })
    .first()
    .click();
  await expect(
    page.getByRole("heading", { name: "Edit quota contract" }),
  ).toBeVisible();
  await page.getByRole("button", { name: "Close", exact: true }).click();
  await page.getByRole("button", { name: "API tokens", exact: true }).click();
  const original = page
    .locator(".window-bar")
    .filter({ hasText: "Original token" });
  const confirmation = page.waitForEvent("dialog").then(async (dialog) => {
    const text = dialog.message();
    await dialog.dismiss();
    return text;
  });
  await original.getByRole("button", { name: "Revoke" }).click();
  expect(await confirmation).toContain("Revoke your original SoCPool token?");
  await page
    .getByRole("button", { name: "Create API token", exact: true })
    .click();
  const token = page.getByLabel("New API token");
  await expect(token).toBeVisible();
  const secret = await token.inputValue();
  expect(secret.length).toBeGreaterThan(20);
  const auth = { Authorization: `Bearer ${secret}` };
  expect((await request.get("/api/v1/me", { headers: auth })).status()).toBe(
    200,
  );
  const row = page
    .locator(".window-bar")
    .filter({ hasText: secret.slice(0, 11) });
  await row.getByRole("button", { name: "Revoke", exact: true }).click();
  await expect(row.getByText("Revoked", { exact: true })).toBeVisible();
  expect((await request.get("/api/v1/me", { headers: auth })).status()).toBe(
    401,
  );
});
