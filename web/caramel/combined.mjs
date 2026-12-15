// End-to-end test of the combined daemon using disposable databases.
import { chromium, expect } from "@playwright/test";
import { spawn } from "node:child_process";
import { once } from "node:events";
import { mkdtemp, rm, writeFile } from "node:fs/promises";
import { tmpdir } from "node:os";
import { resolve, join } from "node:path";
import { randomUUID } from "node:crypto";

const dir = await mkdtemp(join(tmpdir(), "caramel-test-"));
const password = randomUUID();
const address = "127.0.0.1:18100";
const origin = "http://" + address;
await writeFile(
  join(dir, "test.toml"),
  `
libraries = []
[server]
listen = "${address}"
databasePath = "test.db"
[scanner]
scanOnStart = false
autoScan = false
[integrations]
tmdbReadAccessToken = "fixture"
`,
);
const child = spawn(resolve(process.env.POPCORND || "popcornd"), ["-config", "test.toml"], {
  cwd: dir,
  stdio: "inherit",
  env: { PATH: process.env.PATH, HOME: dir, POPCORN_ADMIN_PASSWORD: password },
});
const exit = once(child, "exit");
let browser;
try {
  await expect
    .poll(
      async () =>
        child.exitCode === null &&
        (await fetch(origin + "/api/health")
          .then((res) => res.ok)
          .catch(() => false)),
    )
    .toBe(true);
  browser = await chromium.launch({
    executablePath: process.env.CHROMIUM || "/usr/bin/chromium",
  });
  const page = await browser.newPage();
  page.on("pageerror", (error) => console.error(error));
  await page.goto(origin + "/caramel/settings");
  await page.getByLabel("Account name").fill("admin");
  await page.getByLabel("Password").fill(password);
  await page.getByRole("button", { name: "Sign in" }).click();
  await expect(
    page.getByRole("heading", { name: "Settings", exact: true }),
  ).toBeVisible();
  await page.goto(origin + "/caramel/popcorn");
  await expect(
    page.getByText("Now Playing and requests use your Popcorn account."),
  ).toBeVisible();
  await expect(page.locator("input[type=password]")).toHaveCount(0);
  await page.goto(origin + "/caramel/trakt");
  await expect(
    page.getByRole("link", { name: "Manage Trakt in Popcorn" }),
  ).toHaveAttribute("href", "/settings/trakt");
  await expect(page.getByRole("button", { name: "Connect Trakt" })).toHaveCount(
    0,
  );
  await page.goto(origin + "/");
  const link = page.getByRole("link", { name: "Caramel", exact: true });
  await expect(link).toBeVisible();
  await page.route("**/caramel/api/v1/tmdb/**", (route) =>
    route.fulfill({ json: { results: [] } }),
  );
  await link.click();
  await expect(page).toHaveURL(origin + "/caramel/");
  await page.getByRole("button", { name: "Profile · admin" }).first().click();
  await page.getByRole("button", { name: "Sign out" }).click();
  await expect(page.getByRole("button", { name: "Sign in" })).toBeVisible();
  expect((await page.request.get(origin + "/api/auth/me")).status()).toBe(401);
  await page.goto(origin + "/");
  await page.getByLabel("Username").fill("admin");
  await page.getByLabel("Password").fill(password);
  await page.getByRole("button", { name: "Sign in" }).click();
  await link.click();
  await expect(
    page.getByRole("button", { name: "Profile · admin" }).first(),
  ).toBeVisible();
  console.log("Shared sign-in, navigation and logout passed.");
} finally {
  await browser?.close();
  child.kill();
  await exit;
  await rm(dir, { recursive: true, force: true });
}
