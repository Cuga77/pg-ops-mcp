const { test, expect } = require("@playwright/test");

async function ready(page) {
  await expect(page.locator("#result")).not.toHaveAttribute("aria-busy", "true");
  await expect(page.locator("#error")).toBeHidden();
}

test.beforeEach(async ({ page }) => {
  await page.goto("/practice.html");
  await expect(page.locator(".metric")).toHaveCount(3);
});

test("editing the filter keeps the measured cards and the MCP response", async ({ page }) => {
  const actions = [];
  page.on("request", (r) => {
    if (r.method() === "POST") actions.push(r.postDataJSON().action);
  });
  const card = await page.locator("#result article").first().elementHandle();
  const id = page.locator("#history input[name=id]");
  await expect(page.locator("nav button")).toHaveCount(3);
  await id.fill("3200");
  await expect(id).toBeFocused();
  await expect(page.locator("[value=index]")).toBeDisabled();
  await expect(page.locator("#caption")).toContainText("№ 42");
  await expect(page.locator("#raw")).toBeEnabled();
  expect(actions).toEqual([]);
  expect(await card.evaluate((node) => node.isConnected)).toBe(true);
  await id.press("Enter");
  await ready(page);
  await expect(page.locator("#caption")).toContainText("№ 3200");
  await expect(page.locator("#result pre")).toContainText("user_id = 3200");
  expect(await card.evaluate((node) => node.isConnected)).toBe(true);
  await page.click('[data-tab="history"]');
  expect(actions).toEqual(["diagnose"]);
});

test("inspection and index trial expose all four real MCP calls", async ({ page }) => {
  await page.click("[value=index]");
  await expect(page.locator(".matrix")).toHaveCount(2);
  await expect(page.locator(".note")).toContainText("Совпали все 10");
  await page.click("[data-tool=explain_query]");
  await expect(page.locator("dialog option")).toHaveCount(4);
  await expect(page.locator("dialog pre")).toContainText("orders_user_idx");
  await page.selectOption("dialog select", { index: 0 });
  await expect(page.locator("dialog pre")).toContainText("inspect_slow_queries");
  await page.click("#close");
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
  await expect(page.locator("#result .note")).toContainText("удалось обновить");
  await expect(page.locator(".green .big")).toHaveText("0");
});

test("a late response cannot overwrite another tab or a newer draft", async ({ page }) => {
  const id = page.locator("#history [name=id]");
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
  await id.fill("555");
  await page.click('[value="diagnose"]');
  await id.fill("123");
  await page.click('[data-tab="broker"]');
  deliver();
  await expect(page.locator("#result .flow")).toBeVisible();
  await page.click('[data-tab="history"]');
  await expect(id).toHaveValue(/123/);
  await expect(page.locator("#result")).toContainText("555");
  await expect(page.locator("#caption")).toContainText("Предыдущий замер");
  await page.route("**/api/run", (route) => route.fulfill({ status: 409, body: "Стенд занят" }), {
    times: 1,
  });
  await page.click('[value="diagnose"]');
  await expect(page.locator("#error")).toHaveText("Стенд занят");
  await expect(page.locator("#result")).toContainText("555");
  await page.click('[value="diagnose"]');
  await expect(page.locator("#result")).toContainText("123");
  await expect(page.locator("#error")).toBeHidden();
});

test("warehouse shows the difference between undelivered and unconfirmed orders", async ({ page }) => {
  await page.click('[data-tab="broker"]');
  await page.fill("#broker input", "2");
  await page.click('[value="publish"]');
  const counts = page.locator(".flow .big");
  await expect(counts).toHaveText(["2", "0", "0"]);
  await page.click('[value="fetch"]');
  await expect(counts).toHaveText(["0", "2", "0"]);
  await expect(page.locator("#broker input")).toBeDisabled();
  await page.click('[value="ack"]');
  await expect(counts).toHaveText(["0", "0", "2"]);
  await page.click('[value="purge"]');
  await expect(counts).toHaveText(["0", "0", "0"]);
});

test("the diagnosis stays visible on short laptop screens", async ({ page }) => {
  await page.evaluate(() => document.fonts.ready);
  for (const [width, height] of [
    [1366, 650],
    [1280, 620],
    [1024, 640],
  ]) {
    await page.setViewportSize({ width, height });
    await expect(page.locator("#result .note")).toBeInViewport({ ratio: 1 });
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(width);
  }
  await page.click("[value=index]");
  await expect(page.locator(".matrix")).toHaveCount(2);
  await expect(page.locator("#result .note")).toBeInViewport({ ratio: 1 });
});
