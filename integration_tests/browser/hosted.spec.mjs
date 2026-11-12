import {test as base, expect} from "@playwright/test";
import {spawn} from "node:child_process";
import {fileURLToPath} from "node:url";
import {createDecision} from "./fixtures.mjs";

const test = base.extend({
  hosted: async ({}, use) => {
    const root = fileURLToPath(new URL("../../", import.meta.url));
    const child = spawn(`${root}/bin/hosted-browser-fixture`, [], {cwd: root, stdio: ["ignore", "pipe", "pipe"]});
    const closed = new Promise(resolve => child.once("close", resolve));
    try {
      const config = await new Promise((resolve, reject) => {
        const timer = setTimeout(() => reject(new Error("Hosted fixture did not start")), 15000);
        let output = "";
        child.stdout.on("data", chunk => { output += chunk; if (output.includes("\n")) { clearTimeout(timer); resolve(JSON.parse(output.trim())); } });
        child.once("error", error => { clearTimeout(timer); reject(error); });
        child.once("exit", code => { clearTimeout(timer); reject(new Error(`Fixture exited (${code})`)); });
      });
      await use(config);
    } finally { child.kill("SIGTERM"); const force = setTimeout(() => child.kill("SIGKILL"), 4000); await closed; clearTimeout(force); }
  },
});
test.use({ignoreHTTPSErrors:true});

test("owner login and separate phone browser exchange a one-use link, reply and revoke", async ({page, browser, hosted}) => {
  const errors = [];
  page.on("pageerror", error => errors.push(error.message));
  await page.goto(hosted.url);
  await expect(page).toHaveURL(/\/login$/);
  await page.locator("#access-token").fill(hosted.token);
  await page.getByRole("button", {name:"Sign in", exact:true}).click();
  await expect(page.locator("#irc-status")).toHaveText("Live room connected");
  await createDecision(page, "Continue only this decision");
  await page.locator("#handoff-button").click();
  await expect(page.locator("#device-link-panel")).toBeVisible();
  const link = await page.locator("#device-link").inputValue();
  const phoneContext = await browser.newContext({ignoreHTTPSErrors:true, viewport:{width:390,height:844}});
  try {
    const phone = await phoneContext.newPage();
    phone.on("pageerror", error => errors.push(error.message));
    await phone.goto(link);
    await expect(phone.locator("#phone-context h2")).toHaveText("Continue only this decision");
    expect(new URL(phone.url()).hash).toBe("");
    await phone.locator("#phone-text").fill("A reply from the paired phone 🌱");
    await phone.locator('#phone-form button[type="submit"]').click();
    await expect(phone.locator("#phone-context")).toContainText("A reply from the paired phone 🌱");
    await phone.reload();
    await expect(phone.locator("#phone-context h2")).toHaveText("Continue only this decision");
    const denied = await phone.request.get(new URL("/api/state", link).href);
    expect(denied.status()).toBe(403);
    await page.locator("#end-device-link").click();
    await expect(phone.locator("#phone-context")).toContainText("ended or expired");
    await expect(phone.locator("#phone-form")).toBeHidden();
    await page.locator("#sign-out").click();
    await expect(page).toHaveURL(/\/login$/);
    expect((await page.request.get(new URL("/api/state", link).href)).status()).toBe(401);
    expect(errors).toEqual([]);
  } finally { await phoneContext.close(); }
});
