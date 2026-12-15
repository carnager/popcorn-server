import { test, expect } from "@playwright/test";
test.use({ baseURL: "http://127.0.0.1:18099" });
test("local profile, plays, ratings and logout", async ({ page }, info) => {
  await page.route("**/api/v1/tmdb/**", async (route) => {
    const key = new URL(route.request().url()).pathname.split("tmdb/")[1];
    if (key === "saved") return route.continue();
    if (key === "movie/12")
      return route.fulfill({
        json: { id: 12, title: "Silent Harbor", release_date: "2021-06-02" },
      });
    if (key === "tv/12")
      return route.fulfill({
        json: {
          id: 12,
          name: "Sky",
          seasons: [{ season_number: 1, name: "First season" }],
        },
      });
    if (key === "tv/12/season/1")
      return route.fulfill({
        json: { episodes: [{ episode_number: 1, name: "Wind" }] },
      });
    return route.fulfill({ json: { results: [] } });
  });
  const name = "viewer" + info.project.name;
  const profile = page.getByRole("button", { name: /^Profile ·/ });
  await page.goto("/history");
  await profile.click();
  await page.getByRole("button", { name: "Create a local account" }).click();
  await page.getByRole("dialog").getByLabel("Account name").fill(name);
  await page
    .getByRole("dialog")
    .getByLabel("Password")
    .fill("a fictional test passphrase");
  await page
    .getByRole("button", { name: "Create account", exact: true })
    .click();
  await expect(profile).toHaveAccessibleName("Profile · " + name);
  await page.goto("/movie/12");
  await page.getByRole("button", { name: "Save Silent Harbor" }).click();
  await expect(
    page.getByRole("button", { name: "Remove Silent Harbor" }),
  ).toBeVisible();
  await page.getByRole("combobox").selectOption("9");
  await expect(page.getByRole("combobox")).toHaveValue("9");
  await page.getByRole("button", { name: "Mark watched" }).click();
  await page.getByText("Log rewatch").click();
  await expect(page.getByText(/Watched 2 times/)).toBeVisible();
  await page.getByRole("button", { name: "Undo" }).click();
  await expect(page.getByText(/Watched 2 times/)).toHaveCount(0);
  await page.getByText("Log rewatch").click();
  await expect(page.getByText(/Watched 2 times/)).toBeVisible();
  await page.goto("/tv/12");
  await page.getByText(/1\. Wind/).click();
  await page.getByRole("button", { name: "Mark watched" }).click();
  await expect(page.getByText("1 of 1 watched")).toBeVisible();
  await page.goto("/history");
  await expect(page.getByText(/3 plays/)).toBeVisible();
  await expect(page.getByText(/Rewatch.*9\/10/)).toBeVisible();
  await page
    .getByRole("button", { name: "Remove play of Silent Harbor" })
    .first()
    .click();
  await page.getByRole("button", { name: "Remove play", exact: true }).click();
  await expect(page.getByText(/2 plays/)).toBeVisible();
  await page.goto("/saved");
  await page.getByText("Unwatched").click();
  await expect(
    page.getByText("No saved titles match this filter."),
  ).toBeVisible();
  await page.getByText("Rated", { exact: true }).click();
  await expect(page.getByText("Silent Harbor").first()).toBeVisible();
  await profile.click();
  await page.getByRole("button", { name: "Sign out" }).click();
  await expect(profile).toHaveAccessibleName("Profile · Guest");
  await page.goto("/history");
  await expect(page.getByText(/No watches this month/)).toBeVisible();
});

test("Trakt authorization, preview and explicit watchlist upload", async ({
  page,
}, info) => {
  await page.route("**/api/v1/catalog", (route) =>
    route.fulfill({
      json: { provider: "tmdb", profile: { id: "user-88", name: "Test" } },
    }),
  );
  await page.route("**/api/v1/history", (route) =>
    route.fulfill({ json: { plays: [], ratings: {} } }),
  );
  await page.route("**/api/v1/wishlist", (route) =>
    route.fulfill({ json: [] }),
  );
  const actions: string[] = [];
  let linked = false,
    applied = false;
  await page.route("**/api/v1/trakt/*", (route) => {
    const action = route.request().url().split("/").pop()!;
    actions.push(action);
    if (action === "poll") linked = true;
    if (action === "apply") applied = true;
    return route.fulfill({
      json: {
        configured: true,
        name: linked ? "Alice" : undefined,
        verification: "https://auth.trakt.tv/activate",
        code: action === "connect" ? "ABCDEFG" : undefined,
        interval: 0.3,
        phase:
          action === "start" ? "history" : action === "next" ? "preview" : "",
        page: 1,
        plays: 33,
        ratings: 4,
        saved: 9,
        conflicts: 1,
        skipped: 2,
        last: applied ? 1800000000 : 0,
        queued: action === "upload" ? 9 : 0,
      },
    });
  });
  await page.goto("/settings");
  await page.getByRole("link", { name: "Trakt", exact: true }).click();
  await page.getByText("Connect Trakt", { exact: true }).click();
  await expect(page.getByText("ABCDEFG")).toBeVisible();
  await page.getByText("Preview import").click();
  await expect(page.getByText("New plays")).toBeVisible();
  await expect(page.getByText("33", { exact: true })).toBeVisible();
  expect(actions).not.toContain("apply");
  await page.getByText("Apply import").click();
  await expect(page.getByText(/Last import/)).toBeVisible();
  expect(actions).not.toContain("upload");
  page.once("dialog", (dialog) => dialog.accept());
  await page.getByText("Send existing saves to Trakt").click();
  await expect(page.getByText(/Pending watchlist changes/)).toBeVisible();
  expect(
    await page.evaluate(() => document.documentElement.scrollWidth),
  ).toBeLessThanOrEqual(info.project.use.viewport!.width);
});

test("For you respects personal history, genre choices, hidden titles and undo", async ({
  page,
}, info) => {
  const api = page.request;
  const login = await api.post("/api/v1/register", {
    data: {
      name: "taste" + info.project.name,
      password: "another fictional password",
    },
  });
  expect(login.status()).toBe(204);
  await api.put("/api/v1/ratings", { data: { target: "movie/1", score: 9 } });
  await api.put("/api/v1/ratings", { data: { target: "movie/4", score: 2 } });
  await api.put("/api/v1/wishlist/movie/5");
  await api.post("/api/v1/history", {
    data: { target: "tv/8/1/1", name: "Seen", nonce: "test-watched-event" },
  });
  const comedy = { id: 2, title: "Light", genre_ids: [35] };
  const horror = { id: 3, title: "Dark", genre_ids: [27, 35] };
  const drama = { id: 6, title: "Deep", genre_ids: [18], vote_average: 9 };
  await page.route("**/api/v1/tmdb/**", (route) => {
    const url = new URL(route.request().url()),
      path = url.pathname.split("tmdb/")[1];
    if (path.startsWith("genres/"))
      return route.fulfill({
        json: {
          genres: [
            { name: "Comedy", id: 35 },
            { name: "Horror", id: 27 },
            { name: "Drama", id: 18 },
          ],
        },
      });
    if (path === "movie/1")
      return route.fulfill({
        json: {
          title: "Best",
          recommendations: { results: [drama, comedy, horror] },
        },
      });
    if (path === "browse")
      return route.fulfill({
        json: {
          results:
            url.searchParams.get("kind") === "tv"
              ? [{ id: 8, name: "Seen" }]
              : [
                  comedy,
                  horror,
                  drama,
                  { id: 5, title: "Saved already" },
                  { id: 4, title: "Bad" },
                ],
        },
      });
    return route.fulfill({ json: { results: [] } });
  });
  await page.goto("/");
  const picks = page.locator(".picks");
  await expect(picks.locator(".card b").first()).toHaveText("Deep");
  await expect(picks.locator(".card b")).toHaveCount(3);
  await picks.getByText("Tune recommendations").click();
  const favorite = page.getByRole("button", { name: "Favorite · Comedy" });
  await favorite.click();
  await expect(favorite).toHaveAttribute("aria-pressed", "true");
  await page.getByRole("button", { name: "Dislike · Horror" }).click();
  await expect(
    page.getByRole("button", { name: "Dislike · Horror" }),
  ).toHaveAttribute("aria-pressed", "true");
  await page.reload();
  await expect(favorite).toHaveAttribute("aria-pressed", "true");
  await page.getByRole("link", { name: "For you", exact: true }).click();
  await expect(picks.locator(".card b")).toHaveText(["Light", "Deep"]);
  await expect(picks.getByText(/Comedy · You rated Best 9\/10/)).toBeVisible();
  const hide = page.getByRole("button", { name: "Not interested · Light" });
  await hide.click();
  await expect(picks.locator(".card b")).toHaveText(["Deep"]);
  await page.getByText("Undo").click();
  await expect(hide).toBeVisible();
  await hide.click();
  await expect(hide).toHaveCount(0);
  await page.reload();
  await expect(picks.locator(".card b")).toHaveText(["Deep"]);
  await picks.getByText("Tune recommendations").click();
  await page.getByText("Restore", { exact: true }).click();
  await expect(page.getByText("Hidden titles")).toHaveCount(0);
  await page.getByRole("link", { name: "For you", exact: true }).click();
  await expect(hide).toBeVisible();
  expect(
    await page.evaluate(() => document.documentElement.scrollWidth),
  ).toBeLessThanOrEqual(info.project.use.viewport!.width);
});

test("TV picks use episode history and paginate past forty titles", async ({
  page,
}, info) => {
  await page.request.post("/api/v1/register", {
    data: {
      name: "series" + info.project.name,
      password: "another fictional password",
    },
  });
  await page.request.post("/api/v1/history", {
    data: { target: "tv/3/1/1", name: "Source", nonce: "test-series-play-1" },
  });
  await page.route("**/api/v1/tmdb/**", (route) => {
    const url = new URL(route.request().url()),
      path = url.pathname.split("tmdb/")[1];
    if (path === "tv/3")
      return route.fulfill({
        json: {
          name: "Source",
          recommendations: {
            results: Array.from({ length: 8 }, (_, id) => ({
              id: 100 + id,
              name: "Related " + id,
              genre_ids: [18],
              first_air_date: "2021-08-01",
              vote_average: 8.1,
            })),
          },
        },
      });
    if (path === "browse") {
      const tv = url.searchParams.get("kind") === "tv";
      const start = url.searchParams.get("list") === "rated" ? 30 : 10;
      return route.fulfill({
        json: {
          results: tv
            ? Array.from({ length: 20 }, (_, i) => ({
                id: start + i,
                name: "Show " + (start + i),
              }))
            : [{ id: 3, title: "Movie" }],
        },
      });
    }
    return route.fulfill({
      json: { genres: [{ id: 18, name: "Drama" }], results: [] },
    });
  });
  await page.goto("/");
  const picks = page.locator(".picks");
  await picks.getByRole("button", { name: "TV", exact: true }).click();
  await picks.getByRole("link", { name: "See all For you" }).click();
  await expect(
    picks.getByRole("button", { name: "TV", exact: true }),
  ).toHaveAttribute("aria-pressed", "true");
  await expect(picks.locator(".card b").first()).toHaveText("Related 0");
  await expect(picks.locator(".card")).toHaveCount(12);
  for (let i = 2; i <= 4; i++) {
    await page.getByRole("link", { name: "Next page" }).click();
    await expect(page.getByText("Page " + i + " of 4")).toBeVisible();
  }
  await expect(picks.locator(".card b").last()).toHaveText("Show 49");
  await picks.getByRole("button", { name: "Movies", exact: true }).click();
  await expect(picks.locator(".card b")).toHaveText(["Movie"]);
  await expect(page).not.toHaveURL(/page=/);
  await page.goto("/discover");
  await page
    .getByLabel("Collection")
    .selectOption({ label: "Recommended for you" });
  await expect(picks.locator(".card b")).toHaveText(["Movie"]);
  await page.getByRole("button", { name: "TV", exact: true }).click();
  await expect(page.getByLabel("Collection")).toHaveValue("recommended");
  await expect(picks.locator(".card b").first()).toHaveText("Related 0");
  await page.getByRole("link", { name: "Next page" }).click();
  await expect(page.getByText("Page 2 of 4")).toBeVisible();
  await page.getByLabel("Genre").selectOption("18");
  await expect(picks.locator(".card")).toHaveCount(8);
  await expect(page).not.toHaveURL(/page=/);
  await page.getByLabel("Decade").selectOption("1990");
  await expect(picks.locator(".card")).toHaveCount(0);
  await page.getByText("Clear filters").click();
  await expect(picks.locator(".card")).toHaveCount(12);
  await page.evaluate(() => localStorage.setItem("caramel.ui", "de"));
  await page.reload();
  await expect(
    page.getByRole("heading", { name: "Für dich empfohlen" }),
  ).toBeVisible();
  await expect(picks.locator(".card")).toHaveCount(12);
});

test("Popcorn mini player opens movie and episode details directly", async ({
  page,
}, info) => {
  await page.request.post("/api/v1/register", {
    data: {
      name: "live" + info.project.name,
      password: "another fictional password",
    },
  });
  let linked = false;
  let movie = false;
  await page.route("**/api/v1/popcorn", (route) => {
    const req = route.request();
    if (req.method() === "POST") {
      expect(req.postDataJSON()).toEqual({
        username: "viewer",
        password: "fictional input",
      });
      linked = true;
    }
    if (req.method() === "DELETE") linked = false;
    return route.fulfill({
      json: {
        configured: true,
        server: "http://127.0.0.1:8097",
        name: linked ? "viewer" : "",
        items: linked
          ? [
              {
                kind: movie ? "movie" : "episode",
                title: "Flight",
                showTitle: "Sky",
                episodeTitle: "Flight",
                seasonNumber: 2,
                episodeNumber: 3,
                tmdbId: "42",
                state: "playing",
                positionMs: 12000,
                durationMs: 90000,
              },
            ]
          : [],
      },
    });
  });
  await page.route("**/api/v1/tmdb/**", (route) =>
    route.fulfill({ json: { results: [] } }),
  );
  await page.goto("/settings");
  await page.getByRole("link", { name: "Popcorn" }).click();
  await page.getByLabel("Popcorn username").fill("viewer");
  await page
    .locator(".popcorn-settings input[type=password]")
    .fill("fictional input");
  await page
    .locator(".popcorn-settings")
    .getByRole("button", { name: "Sign in" })
    .click();
  await expect(page.getByText("Now playing")).toBeVisible();
  await page.goto("/history");
  const bar = page.getByRole("link", { name: /Now playing/ });
  await expect(bar).toContainText("S2E3");
  await expect(bar).toContainText("0:12 / 1:30");
  const box = (await bar.boundingBox())!;
  const sidebar = (await page.locator("aside").boundingBox())!;
  const viewport = page.viewportSize()!;
  const mobile = viewport.width <= 850;
  expect(box.x).toBe(mobile ? 0 : sidebar.width);
  expect(box.x + box.width).toBe(viewport.width);
  expect(box.y + box.height).toBe(mobile ? sidebar.y : viewport.height);
  await bar.click();
  await expect(page).toHaveURL(/\/tv\/42\?season=2&episode=3$/);
  movie = true;
  await page.goto("/history");
  await bar.click();
  await expect(page).toHaveURL(/\/movie\/42$/);
  await page.goto("/popcorn");
  await page.getByRole("button", { name: "Disconnect" }).click();
  await expect(page.getByLabel("Popcorn username")).toBeVisible();
  await expect(page.getByText("Now playing")).toHaveCount(0);
});

test("bulk watches skip future episodes and preserve previous plays on undo", async ({
  page,
}, info) => {
  const registration = await page.request.post("/api/v1/register", {
    data: {
      name: "batch" + info.project.name,
      password: "another fictional password",
    },
  });
  expect(registration.status()).toBe(204);
  await page.route("**/api/v1/tmdb/**", (route) => {
    const path = new URL(route.request().url()).pathname;
    if (path.endsWith("tv/42"))
      return route.fulfill({
        json: {
          id: 42,
          name: "Sky",
          seasons: [1, 2].map((n) => ({
            name: "Season " + n,
            season_number: n,
          })),
        },
      });
    if (path.includes("/season/"))
      return route.fulfill({
        json: {
          episodes: ["2000-01-01", "2000-01-02", "2999-01-01", null].map(
            (air_date, i) => ({
              name: "Part " + (i + 1),
              episode_number: i + 1,
              air_date,
              overview: "A synopsis.",
            }),
          ),
        },
      });
    return route.fulfill({ json: { results: [] } });
  });
  await page.goto("/tv/42?season=2");
  const first = page.locator(".episode-row").first();
  await first.getByText("Save episode").click();
  await expect(first.getByText("Remove episode")).toBeVisible();
  await first.getByText("Mark watched").click();
  await expect(page.getByText("1 of 4 watched")).toBeVisible();
  await page.getByText("Mark season watched").click();
  const confirm = page
    .getByRole("dialog")
    .getByRole("button", { name: "Mark watched" });
  await confirm.click();
  await expect(page.getByText("2 of 4 watched")).toBeVisible();
  await page.getByText("Undo").click();
  await expect(page.getByText("1 of 4 watched")).toBeVisible();
  await page.getByText("Mark show watched").click();
  await confirm.click();
  await expect(page.getByText("2 of 4 watched")).toBeVisible();
  const activity = await (await page.request.get("/api/v1/activity")).json();
  expect(
    activity.plays.map((p: { target: string }) => p.target).sort(),
  ).toEqual(["tv/42/1/1", "tv/42/1/2", "tv/42/2/1", "tv/42/2/2"]);
  await page.goto("/saved");
  await page.getByText("Sky · S2 E1 · Part 1").click();
  await expect(page).toHaveURL(/tv\/42\?season=2&episode=1/);
  await expect(first).toBeFocused();
});

test("browser preferences migrate once and follow the signed-in profile", async ({
  page,
}, info) => {
  const registration = await page.request.post("/api/v1/register", {
    data: {
      name: "prefs" + info.project.name,
      password: "another fictional password",
    },
  });
  expect(registration.status()).toBe(204);
  await page.addInitScript(() => {
    localStorage.setItem("caramel.ui", "de");
    localStorage.setItem("tmdb.zone", "Europe/Vienna");
  });
  await page.goto("/settings");
  await expect(
    page.getByRole("heading", { name: "Einstellungen", exact: true }),
  ).toBeVisible();
  const read = async () =>
    (await (await page.request.get("/api/v1/catalog")).json()).preferences;
  expect(await read()).toMatchObject({ ui: "de", zone: "Europe/Vienna" });
  await page.locator("select[name=ui]").selectOption("en");
  await page.locator("select[name=region]").selectOption("AT");
  await page.getByText("Einstellungen übernehmen").click();
  await expect(
    page.getByRole("heading", { name: "Home", exact: true }),
  ).toBeVisible();
  expect(await read()).toMatchObject({ ui: "en", region: "AT" });
  await page.goto("/settings");
  await expect(page.locator("select[name=ui]")).toHaveValue("en");
  await expect(page.locator("select[name=region]")).toHaveValue("AT");
});

test("history recovers after an interrupted response without reloading", async ({
  page,
}) => {
  let reads = 0;
  await page.route("**/api/v1/history", (route) => {
    reads++;
    if (reads === 1) return route.abort("connectionreset");
    if (reads === 2) return route.fulfill({ status: 502 });
    return route.fulfill({
      json: {
        plays: [
          {
            id: 1,
            target: "movie/12",
            name: "Restored movie",
            poster: "",
            watched: "2026-10-25T01:15:00Z",
          },
        ],
        ratings: {},
      },
    });
  });
  await page.route("**/api/v1/tmdb/**", (route) =>
    route.fulfill({ status: 404 }),
  );
  await page.goto("/history?month=2026-10");
  await expect(page.getByText("Restored movie").first()).toBeVisible();
  expect(reads).toBe(3);
  await expect(page.getByText("Could not load your activity.")).toHaveCount(0);
});

test("failed history reads never show an empty calendar", async ({ page }) => {
  await page.route("**/api/v1/history", (route) =>
    route.fulfill({ status: 401 }),
  );
  await page.goto("/history");
  await expect(
    page.getByText("Session expired. Reload to continue."),
  ).toBeVisible();
  await expect(
    page.getByRole("button", { name: "Previous month" }),
  ).toHaveCount(0);
  await expect(page.getByRole("button", { name: "Reload" })).toBeVisible();
});
