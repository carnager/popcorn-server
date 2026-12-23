// End-to-end test of the combined daemon using disposable databases.
import { chromium, expect } from "@playwright/test";
import { spawn } from "node:child_process";
import { once } from "node:events";
import { mkdtemp, rm, writeFile } from "node:fs/promises";
import { tmpdir } from "node:os";
import { resolve, join } from "node:path";
import { gzipSync } from "node:zlib";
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
await writeFile(
  join(dir, "test.db.imdb.tsv.gz"),
  gzipSync("tconst\taverageRating\tnumVotes\ntt0012345\t8.3\t412\ntt0067890\t7.1\t11\n"),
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
    page.getByRole("heading", { name: "Now playing" }),
  ).toBeVisible();
  await expect(page.locator("input[type=password]")).toHaveCount(0);
  await expect(page.getByRole("searchbox")).toHaveCount(1);
  await page.goto(origin + "/caramel/trakt");
  await expect(
    page.getByRole("link", { name: "Trakt settings" }),
  ).toHaveAttribute("href", "/settings/trakt");
  await expect(page.getByRole("button", { name: "Connect Trakt" })).toHaveCount(
    0,
  );
  await page.goto(origin + "/");
  const oldDiscover = page.locator(".sections").getByRole("link", { name: "Discover", exact: true });
  const link = page.locator(".sections").getByRole("link", { name: "Caramel", exact: true });
  await expect(link).toBeVisible();
  await expect(oldDiscover).toHaveCount(0);
  await page.getByLabel("Search the library").fill("Berlin & Rome");
  await expect(page.getByRole("link", { name: /request .*Berlin & Rome/i }))
    .toHaveAttribute("href", "/caramel/search?q=Berlin%20%26%20Rome");
  await page.route("**/caramel/api/v1/tmdb/**", (route) =>
    route.fulfill({ json: { results: [] } }),
  );
  const lookups = [];
  await page.route("**/api/caramel/library", (route) => {
    const { kind, ids } = route.request().postDataJSON();
    lookups.push({ kind, ids });
    return route.fulfill({ json: kind === "movie" ? { 42: { libraryId: "films", libraryItemId: 7, imdbRating: 8.3 } } : { 77: { libraryId: "tv", libraryTitle: "Series" } } });
  });
  await page.route("**/caramel/api/v1/tmdb/search?**", (route) =>
    route.fulfill({ json: { results: [
      { id: 42, media_type: "movie", title: "Local movie" },
      { id: 77, media_type: "movie", title: "Missing movie" },
      { id: 77, media_type: "tv", name: "Local show" },
      { id: 42, media_type: "tv", name: "Missing show" },
    ] } }),
  );
  await page.route("**/api/v1/libraries", (route) =>
    route.fulfill({ json: ["Movies", "TV shows", "Family", "Documentaries"].map(
      (name, id) => ({ id: String(id), name }),
    ) }),
  );
  await link.click();
  await expect(page).toHaveURL(origin + "/caramel/");
  const bar = page.locator("#popcorn-nav");
  const search = bar.getByRole("searchbox");
  await expect(bar.locator('[aria-current="page"]')).toHaveText("Caramel");
  await expect(oldDiscover).toHaveCount(0);
  await expect(page.locator("aside")).toHaveCount(0);
  await expect(page.getByRole("link", { name: "Browse", exact: true })).toBeVisible();
  await expect(page.getByRole("searchbox")).toHaveCount(1);
  await expect(bar.getByRole("link", { name: "Movies" })).toHaveAttribute("href", "/library/0");
  await page.keyboard.press("/");
  await expect(search).toBeFocused();
  await search.fill("Berlin");
  await search.press("Enter");
  await expect(page).toHaveURL(origin + "/caramel/search?q=Berlin");
  await expect(page.getByRole("searchbox")).toHaveCount(1);
  await expect(search).toHaveValue("Berlin");
  const availability = page.getByText("In your library", { exact: true });
  await expect(availability).toHaveCount(2);
  for (const name of ["Local movie", "Local show"]) {
    const card = page.locator("article.card").filter({ hasText: name });
    const label = card.getByText("In your library", { exact: true });
    await expect(label).toBeVisible();
    await expect(card.locator(".marks .mark")).toHaveCount(0);
    const poster = await card.locator(".art").boundingBox();
    expect((await label.boundingBox()).y).toBeGreaterThanOrEqual(poster.y + poster.height);
    await expect(card.locator(".pin")).toHaveAttribute("aria-pressed", "false");
    await expect(card).not.toContainText(/Watched|Started/);
  }
  const movie = page.locator("article.card").filter({ hasText: "Local movie" });
  await expect(movie).toContainText("IMDb 8.3");
  const marks = movie.locator(".marks");
  const pin = movie.locator(".pin");
  await expect(marks).toHaveCSS("right", "8px");
  await movie.hover();
  await expect(marks).toHaveCSS("opacity", "0");
  await expect(movie.locator(".library-label")).toHaveCSS("opacity", "1");
  await expect(movie.locator(".card-actions")).toHaveCSS("opacity", "1");
  await expect(pin).toHaveCSS("height", "34px");
  await pin.click();
  await expect(pin).toHaveAttribute("aria-pressed", "true");
  await search.focus();
  await search.hover();
  await expect(marks).toHaveCSS("opacity", "1");
  await expect(marks.locator(".mark-watchlist")).toHaveCSS("background-color", "rgb(244, 123, 53)");
  await pin.focus();
  await expect(movie.locator(".card-actions")).toHaveCSS("opacity", "1");
  await pin.press("Enter");
  await expect(marks.locator(".mark-watchlist")).toHaveCount(0);
  expect(lookups).toHaveLength(2);
  expect(lookups.every(({ ids }) => ids.length === 2)).toBe(true);
  await search.fill("Vienna");
  await expect(page).toHaveURL(origin + "/caramel/search?q=Vienna");
  for (const width of [1440, 860, 390, 320]) {
    await page.setViewportSize({ width, height: 800 });
    await expect(bar.locator('[aria-current="page"]')).toBeInViewport({ ratio: 0.95 });
    const field = await search.boundingBox();
    const nav = await bar.locator(".sections").boundingBox();
    const main = await page.locator("main").boundingBox();
    expect(field.width).toBeGreaterThan(140);
    expect(field.x + field.width).toBeLessThan(width);
    if (width <= 700) expect(nav.y + nav.height).toBe(800);
    else expect(nav.y + nav.height).toBeLessThanOrEqual(main.y);
    expect(nav.x + nav.width <= field.x || nav.y >= field.y + field.height).toBe(true);
  }
  for (const [path, title, rating] of [
    ["movie/42", { id: 42, title: "Local movie", imdb_id: "tt0012345" }, /8.3\/10.*IMDb.*412 votes/],
    ["tv/77", { id: 77, name: "Local show", external_ids: { imdb_id: "tt0067890" } }, /7.1\/10.*IMDb.*11 votes/],
    ["movie/77", { id: 77, title: "Unrated", imdb_id: "tt9999999" }, null],
  ]) {
    await page.route("**/caramel/api/v1/tmdb/" + path + "?*", (route) =>
      route.fulfill({ json: { ...title, vote_average: 6.2, vote_count: 21 } }),
    );
    const lookup = page.waitForResponse((response) => response.url().includes("/api/caramel/imdb/"));
    await page.goto(origin + "/caramel/" + path);
    expect((await lookup).status()).toBe(200);
    const library = page.getByRole("link", { name: "Open in library" });
    if (path === "movie/42") await expect(library).toHaveAttribute("href", "/library/films/item/7");
    else if (path === "tv/77") await expect(library).toHaveAttribute("href", "/library/tv/show/Series");
    else await expect(library).toHaveCount(0);
    const scores = page.locator(".score");
    await expect(scores.filter({ hasText: "TMDB" })).toContainText(/6.2\/10.*TMDB.*21 votes/);
    if (rating) await expect(scores.filter({ hasText: "IMDb" })).toContainText(rating);
    else await expect(scores).toHaveCount(1);
  }
  await bar.getByRole("link", { name: "Home", exact: true }).click();
  await expect(page).toHaveURL(origin + "/");
  await expect(page.getByLabel("Search the library")).toBeVisible();
  await link.click();
  await bar.locator(".avatar").click();
  await bar.getByRole("menuitem", { name: "Sign out" }).click();
  await expect(page.getByRole("button", { name: "Sign in" })).toBeVisible();
  expect((await page.request.get(origin + "/api/auth/me")).status()).toBe(401);
  await page.goto(origin + "/");
  await page.getByLabel("Username").fill("admin");
  await page.getByLabel("Password").fill(password);
  await page.getByRole("button", { name: "Sign in" }).click();
  await link.click();
  await expect(
    bar.locator(".avatar"),
  ).toBeVisible();
  console.log("Shared sign-in, navigation and logout passed.");
} finally {
  await browser?.close();
  child.kill();
  await exit;
  await rm(dir, { recursive: true, force: true });
}
