import { test, expect, type Page } from "@playwright/test";
import { readFileSync } from "node:fs";
import { resolve } from "node:path";

// Exercise both bundles on the same origin, as served by popcornd.
async function mockLibrary(page: Page, account = () => 1) {
  const local = { id: 3, libraryId: "films", title: "Local movie", kind: "movie" };
  const removed: string[] = [];
  await page.route("https://popcorn.test/**", async route => {
    const req = route.request();
    const url = new URL(req.url());
    const path = url.pathname;
    if (path.startsWith("/app/") || path.startsWith("/caramel/assets/")) {
      return route.fulfill({ path: resolve("..", path.slice(1).replace(/^caramel\//, "caramel-dist/")) });
    }
    if (req.resourceType() === "document") {
      const embedded = path.startsWith("/caramel/");
      const file = embedded ? "../caramel-dist/index.html" : "../app/index.html";
      const body = readFileSync(file, "utf8").replaceAll("__ASSETS__", "/app").replace('<base href="/">', '<base href="/caramel/">');
      return route.fulfill({ contentType: "text/html", body });
    }
    if (req.method() === "DELETE") {
      removed.push(path);
      return route.fulfill({ status: 204 });
    }
    const responses: Record<string, unknown> = {
      "/api/auth/me": { id: account(), username: "Viewer", caramel: true },
      "/api/v1/libraries": [{ id: "films", name: "Movies", type: "movie" }, { id: "series", name: "Shows", type: "tv" }],
      "/caramel/api/v1/catalog": { provider: "tmdb", popcornSession: true, profile: { id: "user-1", name: "Viewer" } },
      "/caramel/api/v1/history": { plays: [], ratings: {} },
      "/api/watchlist": {
        items: [local], shows: [],
        ...(url.searchParams.has("catalogue") && {
          missing: [{ target: "movie/10", name: "Paper Sun", year: "2026" }],
          episodes: [{ target: "tv/22/2/3", title: "The pilot" }],
        }),
      },
      "/api/history": { source: "trakt", items: [
        { id: "1", title: "Local movie", item: local },
        { id: "2", title: "The pilot", kind: "episode", target: "tv/22/2/3" },
      ] },
    };
    return route.fulfill({ json: responses[path] ?? [] });
  });
  return removed;
}

test("embedded Caramel shares library lists and links missing titles", async ({ page }) => {
  const removed = await mockLibrary(page);
  await page.goto("https://popcorn.test/caramel/settings");
  await expect(page.locator("aside nav a")).toHaveCount(4);
  await expect(page.locator("aside nav")).not.toContainText(/Saved|History/);
  await page.getByRole("link", { name: "Watchlist", exact: true }).click();
  await expect(page.getByText("Local movie")).toBeVisible();
  await expect(page.getByText("Paper Sun")).toBeVisible();
  await page.getByRole("button", { name: "In library" }).click();
  await expect(page.getByText("Paper Sun")).toHaveCount(0);
  await page.getByRole("button", { name: "Missing" }).click();
  await expect(page.getByText("Local movie")).toHaveCount(0);
  const card = page.locator("a.card").filter({ hasText: "Paper Sun" });
  await expect(card).toHaveAttribute("href", "/caramel/movie/10");
  await card.getByRole("button").click();
  await expect(card).toHaveCount(0);
  expect(removed).toEqual(["/caramel/api/v1/wishlist/movie/10"]);
  await page.getByRole("link", { name: "History", exact: true }).click();
  await expect(page.locator("a.history-row").last()).toHaveAttribute("href", "/caramel/tv/22?season=2&episode=3");
  await expect(page.locator("a.history-row").first()).toHaveAttribute("href", /\/item\/3/);
  await page.getByRole("link", { name: "Viewing calendar" }).click();
  await expect(page.getByRole("heading", { name: "Viewing calendar" })).toBeVisible();
});

test("library sort follows the account and library across navigation and reloads", async ({ page }) => {
  let user = 1;
  await mockLibrary(page, () => user);
  const films = "https://popcorn.test/library/films";
  const sort = page.getByRole("button", { name: /^Sort/ });
  const choose = async (label: string) => {
    await sort.click();
    await page.getByRole("option", { name: label, exact: true }).click();
    await expect(sort).toContainText(label);
  };
  await page.goto(films);
  await choose("Recently added");
  await page.reload();
  await expect(sort).toContainText("Recently added");
  await page.getByRole("link", { name: "Shows", exact: true }).click();
  await expect(sort).toContainText("Title A–Z");
  await choose("Highest rated");
  await page.getByRole("link", { name: "Movies", exact: true }).click();
  await expect(sort).toContainText("Recently added");
  const request = page.waitForRequest(r => new URL(r.url()).pathname === "/api/v1/items");
  await page.reload();
  expect(new URL((await request).url()).searchParams.get("sort")).toBe("mtime");
  await page.goto(films + "?sort=year");
  await expect(sort).toContainText("Oldest");
  user = 2;
  await page.goto(films);
  await expect(sort).toContainText("Title A–Z");
  user = 1;
  await page.reload();
  await expect(sort).toContainText("Recently added");
  await choose("Title A–Z");
  await page.reload();
  await expect(sort).toContainText("Title A–Z");
  await page.getByRole("link", { name: "Shows", exact: true }).click();
  await expect(sort).toContainText("Highest rated");
});
