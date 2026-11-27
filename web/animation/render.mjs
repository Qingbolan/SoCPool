// npm run render regenerates the static set and both reduced-motion poses.
import { chromium } from "@playwright/test";
import { createServer } from "vite";
import { writeFile } from "node:fs/promises";
const server = await createServer({
  optimizeDeps: {
    include: ["three", "three/addons/geometries/RoundedBoxGeometry.js"],
  },
  server: { hmr: false, host: "127.0.0.1", port: 0 },
  logLevel: "error",
});
await server.listen();
let browser;
try {
  browser = await chromium.launch();
  const page = await browser.newPage();
  page.on("pageerror", (e) => console.error(e));
  await page.goto(server.resolvedUrls.local[0] + "animation/preview.html");
  const images = await page.evaluate(async () => {
    const { renderSet } = await import("/animation/set.mjs");
    const set = renderSet(2048);
    const { createStory } = await import("/animation/story.mjs");
    const canvas = document.createElement("canvas");
    const story = await createStory(canvas, set, 1920);
    const capture = (away) => {
      story.draw(0, null, away);
      return canvas.toDataURL("image/webp", 0.956);
    };
    const poses = {
      "duck-set": set,
      "duck-lab": capture(0),
      "duck-away": capture(1),
    };
    story.dispose();
    return poses;
  });
  for (const [name, url] of Object.entries(images)) {
    await writeFile(
      "public/" + name + ".webp",
      Buffer.from(url.split(",")[1], "base64"),
    );
  }
} finally {
  await browser?.close();
  await server.close();
}
