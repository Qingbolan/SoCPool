// Administrative browser workflow. Only secret references enter the grant form.
import { chromium } from "playwright";
import assert from "node:assert/strict";

const origin = "http://127.0.0.1:8081";
const members = ["a", "b", "c"];
const models = {
  "llama3.1:8b": ["/v1/chat/completions"],
  default: ["/v1/chat/completions"],
  "qwen3.6:35b": ["/v1/chat/completions"],
  "qwen3.5:9b": ["/v1/chat/completions"],
  "bge-m3": ["/v1/embeddings"],
  "qwen3-embedding": ["/v1/embeddings"],
};
const expires = new Date(Date.now() + 30 * 86400000).toISOString();
const browser = await chromium.launch();
try {
  const page = await browser.newPage({
    viewport: { width: 1450, height: 960 },
  });
  page.setDefaultTimeout(8000);
  await page.goto(origin);
  assert.equal(new URL(page.url()).origin, origin);
  const form = page.getByRole("form", { name: "Sign in" });
  await form
    .getByLabel("SoCLaaS API key or SoCPool token")
    .fill(process.env.SOCPOOL_TOKEN_A);
  await form
    .getByLabel("Shared password")
    .fill(process.env.SOCPOOL_ACCESS_PASSWORD);
  await form.getByRole("button", { name: "Sign in" }).click();
  await page.getByText("SOCLAAS", { exact: true }).waitFor();
  const listing = () =>
    page.waitForResponse(
      (r) =>
        r.url() === origin + "/api/v1/grants" && r.request().method() === "GET",
    );
  const loaded = listing();
  await page.getByRole("link", { name: "Resources", exact: true }).click();
  const grants = await loaded;
  assert.equal(grants.status(), 200);
  const existing = (await grants.json()).data;
  for (const owner of members) {
    const id = "soclaas-" + owner;
    const alias = "SoCLaaS " + owner.toUpperCase();
    const grant = {
      id,
      alias,
      owner_id: owner,
      project_id: "soclaas",
      members,
      domains: ["soclaas", id],
      models,
      secret_ref: "soclaas/" + owner,
      base_url: "https://soclaas-api.comp.nus.edu.sg",
      status: "active",
      expires_at: expires,
      authorization_ref:
        "owner-consent-abc-" + new Date().toISOString().slice(0, 10),
      shared: true,
      share: 4,
    };
    if (existing.some((g) => g.id === id)) {
      console.log(id, "already registered");
      continue;
    }
    await page
      .getByRole("button", { name: "Register grant", exact: true })
      .click();
    const dialog = page.getByRole("dialog");
    await dialog
      .getByLabel(/Authorization \(JSON/)
      .fill(JSON.stringify(grant, null, 2));
    const registered = page.waitForResponse(
      (r) =>
        r.url() === origin + "/api/v1/grants" &&
        r.request().method() === "POST",
    );
    await dialog
      .getByRole("button", { name: "Register grant", exact: true })
      .click();
    const response = await registered;
    if (response.status() !== 201)
      throw new Error(
        "Registration HTTP " +
          response.status() +
          " " +
          (await response.json()).error?.message,
      );
    await page.getByRole("heading", { name: alias, exact: true }).waitFor();
    console.log("Registered", id, response.status());
  }
  await page.reload();
  await page.getByRole("heading", { name: "SoCLaaS C", exact: true }).waitFor();
  assert.equal(await page.locator(".resource").count(), 3);
  await page.screenshot({
    path: "artifacts/soclaas-resources.png",
    fullPage: true,
    animations: "disabled",
  });
  await page.getByRole("button", { name: "Sign out" }).click();
  await form.waitFor();
} finally {
  await browser.close();
}
