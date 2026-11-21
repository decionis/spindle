import {test as base, expect} from "@playwright/test";
import {spawn} from "node:child_process";
import {mkdtemp, rm} from "node:fs/promises";
import {tmpdir} from "node:os";
import {join} from "node:path";
import {fileURLToPath} from "node:url";

const root = fileURLToPath(new URL("../../", import.meta.url));
export const test = base.extend({
  appURL: async ({}, use) => {
    const data = await mkdtemp(join(tmpdir(), "spindle-browser-"));
    const child = spawn(join(root, "bin/spindle"), ["demo", "--addr", "127.0.0.1:0", "--data", data], {cwd: root, stdio: ["ignore", "pipe", "pipe"]});
    const closed = new Promise((resolve) => child.once("close", resolve));
    let output = "";
    try {
      const url = await new Promise((resolve, reject) => {
        const timer = setTimeout(() => reject(new Error(`Gateway did not start: ${output}`)), 12000);
        child.once("error", (error) => { clearTimeout(timer); reject(error); });
        child.once("exit", (code) => { clearTimeout(timer); reject(new Error(`Gateway exited (${code}): ${output}`)); });
        child.stderr.on("data", (chunk) => { output += chunk; });
        child.stdout.on("data", (chunk) => {
          output += chunk;
          const match = output.match(/Open the workspace:\s+(\S+\/app)/);
          if (match) { clearTimeout(timer); resolve(match[1]); }
        });
      });
      await use(url);
    } finally {
      child.kill("SIGTERM");
      const force = setTimeout(() => child.kill("SIGKILL"), 5000);
      await closed;
      clearTimeout(force);
      await rm(data, {recursive: true, force: true});
    }
  },
  page: async ({page}, use) => {
    const errors = [];
    page.on("pageerror", (error) => errors.push(error.message));
    await use(page);
    expect(errors, "uncaught browser exceptions").toEqual([]);
  },
});
export {expect};

export async function state(page, appURL) {
  const response = await page.request.get(new URL("/api/state", appURL).href);
  expect(response.ok()).toBeTruthy();
  return response.json();
}
export async function createDecision(page, title, body = "Keep the same idempotency key when retrying.") {
  await page.locator("[data-message-id]").first().check();
  await page.locator("#resurrect-button").click();
  await page.locator("#decision-title").fill(title);
  await page.locator("#decision-summary").fill(body);
  const saved = page.waitForResponse((response) => response.url().endsWith("/api/resurrect") && response.request().method() === "POST");
  await page.locator('#resurrect-form button[type="submit"]').click();
  const response = await saved;
  expect(response.status(), await response.text()).toBe(200);
  const article = await response.json();
  await expect(page.locator("#resurrect-dialog")).not.toBeVisible();
  await expect(page.locator("#decision-content h3")).toHaveText(title);
  return article;
}
