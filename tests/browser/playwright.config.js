const { defineConfig } = require("@playwright/test");

const baseURL = "http://127.0.0.1:18787";
module.exports = defineConfig({
  workers: 1,
  use: { baseURL, channel: process.env.BROWSER_CHANNEL },
  webServer: {
    command: "cd ../.. && exec ./bin/demo-test -port 18787",
    url: baseURL,
    timeout: 240000,
    gracefulShutdown: { signal: "SIGTERM", timeout: 15000 },
    reuseExistingServer: false,
  },
});
