const { test, expect } = require("@playwright/test");

async function ready(page) {
  await expect(page.locator("#scan")).toBeEnabled();
  await expect(page.locator("#hint.failed")).toHaveCount(0);
}

async function exchange(page) {
  await page.click("#raw");
  const frame = JSON.parse(await page.locator("dialog pre").innerText());
  await page.click("#close");
  expect(frame.response.id).toBe(frame.request.id);
  expect(frame.response.result._meta["io.modelcontextprotocol/serverInfo"].name).toBe("pg-ops-mcp");
  return frame;
}

test("a blind incident is diagnosed from the selected RPC response and checked again", async ({ page }) => {
  await page.goto("/");
  await ready(page);
  const event = page.waitForResponse("**/api/run");
  await page.click("#incident");
  expect(await (await event).json()).toBeNull();
  await ready(page);
  await expect(page.locator("#calls button")).toHaveCount(0);
  // A new document has no simulator state.
  await page.reload();
  await ready(page);
  await expect(page.locator("#fix")).toBeEnabled();
  await expect(page.locator("#verdict.issue")).toBeVisible();
  const { request, response } = await exchange(page);
  expect(request.method).toBe("tools/call");
  const evidence = JSON.parse(response.result.content[0].text);
  const verdict = page.locator("#verdict");
  switch (request.params.name) {
    case "check_locks_and_bloat":
      for (const field of ["blocking_pid", "blocked_pid"])
        await expect(verdict).toContainText(String(evidence.active_locks[0][field]));
      break;
    case "inspect_broker_lag":
      for (const field of ["num_pending", "num_ack_pending"])
        await expect(verdict).toContainText(String(evidence.streams[0].consumers[0][field]));
      break;
    case "explain_query":
      expect(evidence[0].Plan["Node Type"]).toBe("Seq Scan");
      await expect(verdict).toContainText(String(evidence[0].Plan["Rows Removed by Filter"]));
      break;
    default:
      throw new Error(request.params.name);
  }
  await page.locator("#calls button").first().click();
  const list = await exchange(page);
  expect(list.request.method).toBe("tools/list");
  expect(list.response.result.tools.map((tool) => tool.name)).toContain(request.params.name);
  await page.click("#fix");
  await ready(page);
  await page.click("#scan");
  await ready(page);
  await expect(page.locator("#verdict.ok")).toBeVisible();
  const after = await exchange(page);
  expect(after.request.params.name).toBe(request.params.name);
  expect(after.request.id).not.toBe(request.id);
  await page.click("#reset");
  await ready(page);
});

test("an independent workload is visible on laptop screens without running the simulator in the UI", async ({
  page,
  baseURL,
}) => {
  const run = async (action) => {
    const res = await page.request.post("/api/run", {
      headers: { Origin: baseURL },
      data: { action, id: 42, count: 3 },
    });
    expect(res.ok()).toBeTruthy();
  };
  await run("reset");
  // Reuse cached plans across repeated statistics resets.
  for (let i = 0; i < 7; i++) await run("diagnose");
  const calls = [];
  page.on("request", (r) => {
    if (r.method() === "POST") calls.push(new URL(r.url()).pathname);
  });
  await page.goto("/");
  await ready(page);
  expect(calls).toEqual(Array(5).fill("/api/mcp"));
  await expect(page.locator("#reply")).toContainText("Seq Scan");
  await page.evaluate(() => document.fonts.ready);
  for (const [width, height] of [
    [1366, 650],
    [1280, 620],
    [1280, 720],
    [1440, 900],
    [1024, 640],
  ]) {
    await page.setViewportSize({ width, height });
    await expect(page.locator("#verdict")).toBeInViewport({ ratio: 1 });
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(width);
  }
  await run("reset");
});
