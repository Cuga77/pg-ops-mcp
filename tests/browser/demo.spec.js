const { test, expect } = require("@playwright/test");

async function ready(page) {
  await expect(page.locator("#result")).not.toHaveAttribute("aria-busy", "true");
  await expect(page.locator("#error")).toBeHidden();
}

test.beforeEach(async ({ page }) => {
  await page.goto("/");
  await expect(page.locator(".matrix")).toHaveCount(2);
});

test("editing the filter keeps the measured cards and the MCP response", async ({ page }) => {
  const actions = [];
  page.on("request", (r) => {
    if (r.method() === "POST") actions.push(r.postDataJSON().action);
  });
  const card = await page.locator("#result article").first().elementHandle();
  const id = page.locator("#compare input");
  await page.selectOption("#compare select", "many");
  await id.fill("3200");
  await expect(id).toBeFocused();
  await expect(page.locator(".query")).toContainText("<= 3200");
  await expect(page.locator("#caption")).toContainText("ID = 42");
  await expect(page.locator("#raw")).toBeEnabled();
  expect(actions).toEqual([]);
  expect(await card.evaluate((node) => node.isConnected)).toBe(true);
  await id.press("Enter");
  await ready(page);
  await expect(page.locator("#caption")).toContainText("ID ≤ 3200");
  await expect(page.locator(".detail b").first()).toHaveText("32 000");
  expect(await card.evaluate((node) => node.isConnected)).toBe(true);
  await page.click('[data-tab="compare"]');
  expect(actions).toEqual(["compare"]);
});

test("Enter in the threshold field only reads statistics", async ({ page }) => {
  await page.click('[data-tab="slow"]');
  await ready(page);
  await page.fill("#slow [name=count]", "");
  const threshold = page.locator("#slow [name=minMS]");
  await threshold.fill("0.5");
  const next = page.waitForRequest("**/api/run");
  await threshold.press("Enter");
  expect((await next).postDataJSON()).toEqual({ action: "slow", minMS: 0.5 });
  await ready(page);
  await expect(threshold).toBeFocused();
});

test("polling preserves the lock card, SQL selection and focus", async ({ page }) => {
  await page.click('[data-tab="locks"]');
  await page.click('[value="block"]');
  const sql = page.locator("#result pre").first();
  await expect(sql).toBeVisible();
  const node = await sql.elementHandle();
  const button = page.locator('[value="release"]');
  await button.focus();
  const selected = await node.evaluate((el) => {
    window.getSelection().selectAllChildren(el);
    return window.getSelection().toString();
  });
  const wait = page.locator("#result strong");
  await expect(wait).not.toHaveText(await wait.innerText());
  expect(await node.evaluate((el) => el.isConnected)).toBe(true);
  expect(await page.evaluate(() => window.getSelection().toString())).toBe(selected);
  await expect(button).toBeFocused();
  await button.click();
  await expect(page.locator("#result .empty")).toBeVisible();
});

test("a late response cannot overwrite another tab or a newer draft", async ({ page }) => {
  await page.click('[data-tab="sql"]');
  await ready(page);
  let deliver;
  const gate = new Promise((resolve) => {
    deliver = resolve;
  });
  await page.route(
    "**/api/run",
    async (route) => {
      const response = await route.fetch();
      await gate;
      await route.fulfill({ response });
    },
    { times: 1 },
  );
  await page.fill("textarea", "SELECT id FROM users WHERE id=555");
  await page.click('[value="sql"]');
  await page.fill("textarea", "SELECT id FROM users WHERE id=123");
  await page.click('[data-tab="broker"]');
  deliver();
  await expect(page.locator("#result .flow")).toBeVisible();
  await page.click('[data-tab="sql"]');
  await expect(page.locator("textarea")).toHaveValue(/123/);
  await expect(page.locator("#result")).toContainText("555");
  await expect(page.locator("#caption")).toContainText("Предыдущий результат");
  await page.route("**/api/run", (route) => route.fulfill({ status: 409, body: "Стенд занят" }), {
    times: 1,
  });
  await page.click('[value="sql"]');
  await expect(page.locator("#error")).toHaveText("Стенд занят");
  await expect(page.locator("#result")).toContainText("555");
  await page.click('[value="sql"]');
  await expect(page.locator("#result")).toContainText("123");
  await expect(page.locator("#error")).toBeHidden();
});

test("an empty draft batch size does not block ACK or reset", async ({ page }) => {
  await page.click('[data-tab="broker"]');
  await page.fill("#broker input", "2");
  await page.click('[value="publish"]');
  await page.click('[value="fetch"]');
  const counts = page.locator(".flow .big");
  await expect(counts).toHaveText(["0", "2", "0"]);
  await page.fill("#broker input", "");
  await page.click('[value="ack"]');
  await expect(counts).toHaveText(["0", "0", "2"]);
  await page.click('[value="purge"]');
  await expect(counts).toHaveText(["0", "0", "0"]);
});
