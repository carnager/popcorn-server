import { defineConfig } from "@playwright/test";
export default defineConfig({
  testDir: "tests",
  workers: 1,
  timeout: 15000,
  use: {
    baseURL: "http://127.0.0.1:18098",
    launchOptions: {
      executablePath: process.env.CHROMIUM || "/usr/bin/chromium",
    },
  },
  projects: [390, 1440, 320].map((width) => ({
    name: String(width),
    use: {
      viewport: { width, height: 820 },
      hasTouch: width < 600,
      reducedMotion: "reduce" as const,
    },
  })),
  webServer: [
    {
      env: {
        TRAKT_CLIENT_ID: "",
        POPCORND_URL: "",
        TMDB_READ_TOKEN: "",
      },
      command: "go run ../../internal/caramel/testdata/fixture -addr 127.0.0.1:18098",
      url: "http://127.0.0.1:18098/api/v1/catalog",
    },
    {
      env: {
        TRAKT_CLIENT_ID: "",
        POPCORND_URL: "",
        TMDB_READ_TOKEN: "local-browser-test",
      },
      command:
        "go run ../../internal/caramel/testdata/fixture -proxy -addr 127.0.0.1:18099",
      url: "http://127.0.0.1:18099/api/v1/catalog",
    },
  ],
});
