import { test, expect } from "@playwright/test";

test("the ducks look around, turn away for either credential, then return", async ({
  page,
}) => {
  await page.goto("/");
  const scene = page.locator(".duck-scene canvas");
  const token = page.getByLabel("Original token");
  const password = page.getByLabel("Shared password");
  await expect(scene).toHaveAttribute("data-pose", "studying", {
    timeout: 10000,
  });
  await page.mouse.move(12, 400);
  await expect(scene).toHaveAttribute("data-pose", "watching");
  await page.mouse.move(1100, 215);
  await token.focus();
  await expect(scene).toHaveAttribute("data-pose", "private");
  await token.press("Tab");
  await expect(password).toBeFocused();
  await page.mouse.move(0, 25);
  await expect(scene).toHaveAttribute("data-pose", "private");
  await password.blur();
  await expect(scene).toHaveAttribute("data-pose", "studying");
  await page.getByRole("button", { name: "Pause animation" }).click();
  await password.focus();
  await expect(scene).toHaveAttribute("data-pose", "private");
  await password.blur();
  await expect(scene).not.toHaveAttribute("data-pose", "private");
  await page.getByRole("button", { name: "Play animation" }).click();
  await page.mouse.move(333, 320);
  await expect(scene).toHaveAttribute("data-pose", "watching");
});

test("reduced motion swaps stills, with all sign-in controls visible", async ({
  page,
}) => {
  await page.emulateMedia({ reducedMotion: "reduce" });
  await page.goto("/");
  const poster = page.locator(".duck-scene img");
  await expect(poster).toHaveAttribute("src", "/duck-lab.webp");
  for (const [width, height] of [
    [390, 844],
    [844, 390],
    [375, 667],
    [1366, 768],
    [820, 1180],
  ]) {
    await page.setViewportSize({ width, height });
    for (const c of [
      page.getByLabel("Original token"),
      page.getByLabel("Shared password"),
      page.getByRole("button", { name: "Sign in" }),
      page.getByRole("button", { name: "Play animation" }),
    ]) {
      await expect(c).toBeInViewport({ ratio: 1 });
    }
  }
  await page.getByLabel("Shared password").focus();
  await expect(poster).toHaveAttribute("src", "/duck-away.webp");
  await page.getByLabel("Shared password").blur();
  await expect(poster).toHaveAttribute("src", "/duck-lab.webp");
  await page.getByRole("button", { name: "Play animation" }).click();
  await expect(page.locator("canvas")).toHaveAttribute(
    "data-pose",
    "studying",
    { timeout: 10000 },
  );
});

test("if the 3D set fails to load, the form and both poses still work", async ({
  page,
}) => {
  await page.route("**/duck-set.webp", (route) => route.abort());
  await page.goto("/");
  await expect(page.getByRole("button", { name: /animation/ })).toHaveCount(0);
  await expect(page.getByRole("button", { name: "Sign in" })).toBeEnabled();
  const poster = page.locator(".duck-scene img");
  await expect(poster).toHaveAttribute("src", "/duck-lab.webp");
  await page.getByLabel("Original token").focus();
  await expect(poster).toHaveAttribute("src", "/duck-away.webp");
});

test("clicks select the visible duck and typing takes priority", async ({
  page,
}) => {
  await page.setViewportSize({ width: 1280, height: 800 });
  await page.goto("/");
  const scene = page.locator(".duck-scene canvas");
  await expect(scene).toHaveAttribute("data-pose", "studying", {
    timeout: 10000,
  });
  await page.mouse.click(380, 565);
  await expect(scene).not.toHaveAttribute("data-reaction", /./);
  for (const [name, x, y] of [
    ["headphones", 146, 360],
    ["scholar", 410, 398],
    ["sprout", 650, 447],
  ] as const) {
    await page.mouse.click(x, y);
    await expect(scene).toHaveAttribute("data-reaction", name);
  }
  const token = page.getByLabel("Original token");
  await token.fill("test");
  await expect(scene).not.toHaveAttribute("data-reaction", /./);
  await expect(scene).toHaveAttribute("data-pose", "private");
  await page.mouse.click(410, 398);
  await expect(token).toBeFocused();
  await expect(scene).not.toHaveAttribute("data-reaction", /./);
  const password = page.getByLabel("Shared password");
  await password.fill("incorrect");
  await password.press("Enter");
  await expect(scene).toHaveAttribute("data-reaction", "rejected");
  await page.mouse.move(115, 312);
  await expect(scene).toHaveAttribute("data-pose", "private");
  await expect(scene).not.toHaveAttribute("data-reaction", /./);
  await expect(password).toBeFocused();
  await expect(scene).toHaveAttribute("data-pose", "private");
  await password.blur();
  await expect(scene).toHaveAttribute("data-pose", "studying");
  await page.mouse.move(196, 338);
  await expect(scene).toHaveAttribute("data-pose", "watching");
});

test.describe("touch", () => {
  test.use({ hasTouch: true, viewport: { width: 390, height: 844 } });
  test("tap works on the cropped portrait scene", async ({ page }) => {
    await page.goto("/");
    const scene = page.locator(".duck-scene canvas");
    await expect(scene).toHaveAttribute("data-pose", "studying", {
      timeout: 10000,
    });
    await page.touchscreen.tap(320, 220);
    await expect(scene).toHaveAttribute("data-reaction", "sprout");
    await page.getByRole("button", { name: "Pause animation" }).click();
    await page.touchscreen.tap(200, 185);
    await expect(scene).not.toHaveAttribute("data-reaction", /./);
  });
});
