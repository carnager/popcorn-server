import { test, expect } from "@playwright/test";
const film = {
  title: "Paper Sun",
  media_type: "movie",
  id: 10,
  release_date: "2026-12-10",
  overview: "A test film.",
  vote_count: 80,
  vote_average: 7.13,
};
const show = {
  id: 10,
  name: "Northlight",
  first_air_date: "2015-10-01",
  seasons: [
    { name: "Season one", season_number: 1, air_date: "2015-10-01" },
    { name: "Season two", season_number: 2, air_date: "2026-12-14" },
  ],
};
const director = { id: 10, name: "Léa Winter", job: "Director" };
test.beforeEach(async ({ page }) => {
  const saved: Record<string, unknown> = {};
  await page.route("**/api/v1/**", async (route) => {
    const req = route.request();
    const url = new URL(req.url());
    const key = url.pathname.replace("/api/v1/", "");
    if (key.startsWith("wishlist/")) {
      const title = key.slice(9);
      if (req.method() === "PUT") saved[title] = JSON.parse(req.postData()!);
      else delete saved[title];
      return route.fulfill({ status: 204 });
    }
    const data: Record<string, unknown> = {
      catalog: {
        provider: "tmdb",
        profile: { id: "tmdb-demo", name: "Guest" },
      },
      history: { plays: [], ratings: {} },
      wishlist: Object.keys(saved),
      "tmdb/saved": saved,
      "tmdb/genres/movie": { genres: [{ id: 18, name: "Drama" }] },
      "tmdb/genres/tv": { genres: [{ id: 35, name: "Comedy" }] },
      "tmdb/browse": {
        total_pages: 3,
        results: [
          {
            ...film,
            title:
              url.searchParams.get("page") === "2"
                ? "Second page"
                : url.searchParams.get("language") === "de-DE"
                  ? "Papiersonne"
                  : film.title,
          },
        ],
      },
      "tmdb/cinema": { results: [] },
      "tmdb/premieres": { results: [] },
      "tmdb/returns": { results: [{ show, date: "2026-12-14", season: 2 }] },
      "tmdb/search": {
        total_pages: 2,
        results:
          url.searchParams.get("page") === "2"
            ? [{ ...film, title: "Page two film" }]
            : [film, { ...director, media_type: "person" }],
      },
      "tmdb/trailer/movie/10": { key: "abc_DEF-123" },
      "tmdb/trailer/tv/10": { key: "" },
      "tmdb/movie/10": {
        ...film,
        credits: { cast: [], crew: [director] },
        belongs_to_collection: { id: 5, name: "Sun Trilogy" },
      },
      "tmdb/person/10": {
        ...director,
        combined_credits: { crew: [{ ...film, job: "Director" }], cast: [] },
      },
      "tmdb/collection/5": { name: "Sun Trilogy", parts: [film] },
      "tmdb/tv/10": show,
      "tmdb/tv/10/season/1": {
        episodes: [{ name: "Pilot", episode_number: 1, air_date: null }],
      },
      "tmdb/tv/10/season/2": {
        episodes: [
          { name: "Keeper", episode_number: 1, air_date: "2026-12-14" },
        ],
      },
    };
    if (!Object.hasOwn(data, key)) return route.fulfill({ status: 404 });
    return route.fulfill({
      json: data[key],
      headers: key === "tmdb/movie/10" ? { "X-Caramel-Stale": "true" } : {},
    });
  });
});
test("provider search, credits, collection, cached details and saved summary", async ({
  page,
}) => {
  await page.goto("/search");
  await page.getByRole("searchbox").fill("paper");
  await page.getByText("Paper Sun", { exact: true }).first().click();
  await expect(page.getByText(/cached copy/)).toBeVisible();
  await expect(page.getByText(/7.1\/10/)).toBeVisible();
  await expect(page.getByRole("link", { name: "Trailer" })).toHaveAttribute(
    "href", "https://www.youtube.com/watch?v=abc_DEF-123",
  );
  await page.getByText("Léa Winter").click();
  await expect(page.getByRole("heading", { name: "Directing" })).toBeVisible();
  await page.goBack();
  await page.getByText("Sun Trilogy").click();
  const save = page.getByRole("button", { name: "Save Paper Sun" });
  await expect(save.locator("svg.lucide-bookmark")).toHaveAttribute(
    "fill",
    "none",
  );
  await save.click();
  await expect(
    page.getByRole("button", { name: "Remove Paper Sun" }),
  ).toBeVisible();
  await page.locator("nav").getByText("Saved").click();
  await page.reload();
  const saved = page.getByRole("button", { name: "Remove Paper Sun" });
  await expect(saved.locator("svg.lucide-bookmark")).toHaveAttribute(
    "fill",
    "currentColor",
  );
});
test("regional settings and only the selected season", async ({ page }) => {
  const seasons: string[] = [];
  page.on("request", (req) => {
    const url = new URL(req.url());
    if (url.pathname.includes("/season/")) seasons.push(url.pathname);
  });
  await page.goto("/");
  await expect(page.getByText("Season 2 · Dec 14, 2026")).toBeVisible();
  await page.getByRole("link", { name: "Settings" }).click();
  await page.getByLabel("Catalogue language").selectOption("de-DE");
  await page.getByLabel("Movie release region").selectOption("GB");
  await page.getByLabel("Time zone").selectOption("America/New_York");
  const request = page.waitForRequest("**/tmdb/browse?*list=digital*");
  await page.getByText("Apply settings").click();
  expect((await request).url()).toContain(
    "language=de-DE&region=GB&zone=America%2FNew_York",
  );
  await expect(page.getByText("Papiersonne").first()).toBeVisible();
  await page.getByText("View series").click();
  await expect(page.getByText(/Keeper/)).toBeVisible();
  await expect(page.getByRole("link", { name: "Trailer" })).toHaveAttribute(
    "href", /youtube.com\/results.*Northlight.*2015.*trailer/,
  );
  expect(seasons).toEqual(["/api/v1/tmdb/tv/10/season/2"]);
  await page.getByRole("combobox", { name: "Season" }).selectOption("1");
  await expect(page.locator(".episode-name")).toContainText(
    /Pilot.*Date unknown/,
  );
  expect(seasons).toHaveLength(2);
  expect(
    await page.evaluate(
      () => document.documentElement.scrollWidth <= innerWidth,
    ),
  ).toBe(true);
});

test("Home shelves keep covers compact on phones and wide displays", async ({
  page,
}) => {
  await page.goto("/");
  const shelf = page.locator(".catalogue-shelf .shelf").first();
  const cover = shelf.locator(".card .art").first();
  await expect(cover).toBeVisible();
  const { width, height } = page.viewportSize()!;
  for (const size of width === 1440 ? [1440, 2560] : [width]) {
    await page.setViewportSize({ width: size, height });
    const poster = (await cover.boundingBox())!;
    expect(poster.width).toBeGreaterThanOrEqual(104);
    expect(poster.width).toBeLessThanOrEqual(size < 620 ? 130 : 168);
    const count = size >= 1440 ? 7 : size >= 390 ? 3 : 2;
    const gap = await shelf.evaluate((el) =>
      parseFloat(getComputedStyle(el).columnGap),
    );
    const row = (await shelf.boundingBox())!;
    expect(count * poster.width + (count - 1) * gap).toBeLessThanOrEqual(
      row.width,
    );
  }
});

test("expand a shelf, filter, page and return from details", async ({
  page,
}) => {
  await page.goto("/");
  await page
    .getByRole("link", { name: "See all New digital releases" })
    .click();
  await expect(page.getByLabel("Collection")).toHaveValue("digital");
  await page.getByLabel("Collection").selectOption("rated");
  await page.getByLabel("Genre").selectOption("18");
  await page.getByLabel("Decade").selectOption("1990");
  await page.getByLabel("TMDB rating").selectOption("7");
  await page.getByLabel("Runtime").selectOption("90");
  const request = page.waitForRequest("**/tmdb/browse?*page=2*");
  await page.getByRole("link", { name: "Next page" }).click();
  const q = new URL((await request).url()).searchParams;
  expect(Object.fromEntries(q)).toMatchObject({
    kind: "movie",
    list: "rated",
    page: "2",
    genre: "18",
    score: "7",
    minutes: "90",
    decade: "1990",
  });
  await page.getByText("Second page", { exact: true }).last().click();
  await expect(page.getByRole("heading", { name: "Paper Sun" })).toBeVisible();
  await page.goBack();
  await expect(page.locator('[id="browsemovie/10"]')).toBeFocused();
  await expect(page.getByLabel("Genre")).toHaveValue("18");
  await expect(page.getByText("Page 2 of 3")).toBeVisible();
  await page.getByRole("button", { name: "TV", exact: true }).click();
  await expect(page.getByLabel("Episode length")).toHaveValue("");
  await expect(page.getByLabel("Genre")).toHaveValue("");
  await expect(page.getByText("Page 1 of 3")).toBeVisible();
  await page.getByText("Clear filters").click();
  await expect(page.getByLabel("Decade")).toHaveValue("");
  expect(
    await page.evaluate(
      () => document.documentElement.scrollWidth <= innerWidth,
    ),
  ).toBe(true);
});
test("new searches reset pagination", async ({ page }) => {
  await page.goto("/search?q=paper");
  await page.getByRole("link", { name: "Next page" }).click();
  await expect(page.getByText("Page two film").first()).toBeVisible();
  await page.getByRole("searchbox").fill("other");
  await expect(page.getByText("Page 1 of 2")).toBeVisible();
  await expect(page.getByRole("link", { name: "Previous page" })).toHaveCount(
    0,
  );
});
test("history uses local calendar dates across midnight and the autumn clock change", async ({
  page,
}) => {
  await page.route("**/api/v1/history", (r) =>
    r.fulfill({
      json: {
        ratings: {},
        plays: [
          {
            id: 3,
            target: "movie/10",
            name: "Paper Sun",
            watched: "2026-10-31T23:15:00Z",
          },
          {
            id: 2,
            target: "movie/10",
            name: "Paper Sun",
            watched: "2026-10-25T01:15:00Z",
          },
          {
            id: 1,
            target: "movie/10",
            name: "Paper Sun",
            watched: "2026-10-25T00:15:00Z",
          },
        ],
      },
    }),
  );
  await page.goto("/history?month=2026-10");
  await expect(page.getByText("02:15", { exact: false })).toHaveCount(2);
  await page.getByRole("button", { name: "2026-10-25 · 2 plays" }).click();
  await expect(
    page.getByRole("heading", { name: /Sunday,? 25 Oct/ }),
  ).toBeFocused();
  await page.goto("/history?month=2026-11");
  await expect(page.getByText(/00:15 · Rewatch/)).toBeVisible();
});
test("detail artwork fallbacks, genre browsing and expanded cast restoration", async ({
  page,
}) => {
  await page.route("**/tmdb/movie/11?*", (r) =>
    r.fulfill({
      json: {
        ...film,
        id: 11,
        title:
          "Das außergewöhnliche Leben einer Bibliothekarin im hohen Norden",
        poster_path: "/missing.jpg",
        backdrop_path: "/missing.jpg",
        genres: [{ name: "Drama", id: 18 }],
        credits: {
          crew: [director],
          cast: Array.from({ length: 14 }, (_, i) => ({
            id: 10,
            name: "Actor " + i,
            character: "Character " + i,
            profile_path: "/missing.jpg",
          })),
        },
      },
    }),
  );
  await page.goto("/movie/11");
  await expect(
    page.getByRole("heading", { name: /Das außergewöhnliche/ }),
  ).toBeVisible();
  await expect(page.locator(".cover strong")).toBeVisible();
  await page.getByRole("button", { name: "See all" }).click();
  await page.getByText("Actor 13", { exact: true }).click();
  await expect(page.getByRole("heading", { name: "Directing" })).toBeVisible();
  await page.goBack();
  await expect(page.locator("#cast13")).toBeFocused();
  expect(
    await page.evaluate(
      () => document.documentElement.scrollWidth <= innerWidth,
    ),
  ).toBe(true);
  await page.getByRole("link", { name: "Drama", exact: true }).click();
  await expect(page.getByLabel("Genre")).toHaveValue("18");
});
test("jump to the latest aired season with all episode actions visible", async ({
  page,
}) => {
  await page.route("**/tmdb/tv/10?*", (r) =>
    r.fulfill({
      json: {
        ...show,
        last_episode_to_air: { season_number: 2 },
        seasons: [
          ...show.seasons,
          { season_number: 3, name: "Future", episode_count: 0 },
        ],
      },
    }),
  );
  await page.route("**/tmdb/tv/10/season/2?*", (r) =>
    r.fulfill({
      json: {
        episodes: Array.from({ length: 8 }, (_, i) => ({
          episode_number: i + 1,
          name: "Chapter " + (i + 1),
          overview: "Synopsis " + i,
          runtime: 46,
        })),
      },
    }),
  );
  await page.goto("/tv/10");
  await page.getByRole("button", { name: "3 seasons" }).click();
  await expect(page.getByRole("heading", { name: "Episodes" })).toBeFocused();
  await expect(page.getByRole("combobox", { name: "Season" })).toHaveValue("2");
  const episodes = page.locator(".guide .episode-row");
  await expect(episodes).toHaveCount(8);
  await expect(episodes.last().getByText("Synopsis 7")).toBeVisible();
  for (const name of ["Mark watched", "Save episode", "Request episode"])
    await expect(episodes.last().getByRole("button", { name })).toBeVisible();
  expect(
    await page.evaluate(
      () => document.documentElement.scrollWidth <= innerWidth,
    ),
  ).toBe(true);
});
test("German controls persist independently of English catalogue data", async ({
  page,
}) => {
  await page.goto("/settings");
  await page.getByLabel("Interface language").selectOption("de");
  await expect(page.getByLabel("Catalogue language")).toHaveValue("en-US");
  await page.getByText("Apply settings").click();
  await expect(page.locator("html")).toHaveAttribute("lang", "de");
  await expect(
    page.getByRole("heading", { name: "Start", exact: true }),
  ).toBeVisible();
  await expect(page.getByText("Paper Sun").first()).toBeVisible();
  await page.getByRole("link", { name: "Zur Serie" }).click();
  await expect(
    page.getByRole("heading", { name: "Folgen", exact: true }),
  ).toBeVisible();
  await expect(page.getByText("0 von 1 gesehen")).toBeVisible();
  await page.reload();
  await expect(page.getByRole("link", { name: "Merkliste" })).toBeVisible();
  await page.goto("/movie/10");
  await expect(page.getByText("7,1/10")).toBeVisible();
  await expect(page.getByText("Gesehen", { exact: true })).toBeVisible();
  await expect(page.getByRole("heading", { name: "Handlung" })).toBeVisible();
  expect(
    await page.evaluate(
      () => document.documentElement.scrollWidth <= innerWidth,
    ),
  ).toBe(true);
  await page
    .getByRole("navigation")
    .getByRole("link", { name: "Einstellungen" })
    .click();
  await expect(
    page.getByRole("heading", { name: "Sprache und Region" }),
  ).toBeVisible();
  await expect(
    page.getByRole("heading", { name: "Verbindungen" }),
  ).toBeVisible();
  expect(
    await page.evaluate(
      () => document.documentElement.scrollWidth <= innerWidth,
    ),
  ).toBe(true);
  await expect(page.getByLabel("Katalogsprache")).toHaveValue("en-US");
  await page.getByLabel("Sprache der Oberfläche").selectOption("en");
  await page.getByText("Einstellungen übernehmen").click();
  await expect(
    page.getByRole("heading", { name: "Home", exact: true }),
  ).toBeVisible();
});

test("banner wraps at word boundaries on narrow and wide screens", async ({
  page,
}) => {
  await page.route("**/tmdb/returns?*", (route) =>
    route.fulfill({ json: { results: [] } }),
  );
  await page.route("**/tmdb/browse?*list=trending*", (route) =>
    route.fulfill({
      json: {
        results: [
          {
            ...film,
            title: "Avengers: Doomsday",
            backdrop_path: "/banner.jpg",
          },
        ],
      },
    }),
  );
  await page.goto("/");
  const title = page.locator(".hero h2");
  await expect(title).toHaveText("Avengers: Doomsday");
  await page.evaluate(() => document.fonts.ready);
  const { width, height } = page.viewportSize()!;
  for (const size of width === 1440 ? [1440, 1920, 2560] : [width]) {
    await page.setViewportSize({ width: size, height });
    const hero = (await page.locator(".hero").boundingBox())!;
    const search = (await page.locator(".global-search").boundingBox())!;
    expect(hero.y).toBe(0);
    expect(hero.x + hero.width).toBe(size);
    expect(search.width).toBeLessThanOrEqual(300);
    expect(search.x + search.width).toBeGreaterThan(size - 80);
    expect(search.y + search.height).toBeLessThan(
      (await page.locator(".hero em").boundingBox())!.y,
    );
    const lines = await title.evaluate((el) => {
      const node = el.firstChild!;
      return Array.from(node.textContent!.matchAll(/\S+/g), (match) => {
        const range = document.createRange();
        range.setStart(node, match.index!);
        range.setEnd(node, match.index! + match[0].length);
        return range.getClientRects().length;
      });
    });
    expect(lines, "word fragments at " + size + "px").toEqual([1, 1]);
  }
});

test("imported history shows movie and series posters and handles missing art", async ({
  page,
}) => {
  await page.route("**/api/v1/history", (r) =>
    r.fulfill({
      json: {
        ratings: {},
        plays: ["tv/7/2/5", "tv/7/2/4", "movie/7", "movie/8"].map(
          (target, id) => ({
            id,
            target,
            name: "Imported " + id,
            poster: "",
            watched: "2026-10-25T01:15:00Z",
          }),
        ),
      },
    }),
  );
  await page.route("**/api/v1/tmdb/poster/**", (r) =>
    r.request().url().includes("movie/8")
      ? r.fulfill({ status: 404 })
      : r.fulfill({
          contentType: "image/svg+xml",
          body: '<svg xmlns="http://www.w3.org/2000/svg" width="100" height="150"><rect width="100" height="150" fill="gold"/></svg>',
        }),
  );
  await page.goto("/history?month=2026-10");
  await expect(page.locator('.play img[src*="/poster/tv/7?"]')).toHaveCount(2);
  await expect(
    page.locator('.play img[src*="/poster/movie/7?"]'),
  ).toHaveJSProperty("naturalWidth", 100);
  await expect(page.locator(".play .art svg")).toHaveCount(1);
  await page.goto("/");
  await expect(
    page.locator('a[id^="recent"] img[src*="/poster/tv/7?"]'),
  ).toHaveCount(1);
});

test("imported episodes resolve shared season titles and open the exact episode", async ({
  page,
}) => {
  let calls = 0;
  await page.route("**/api/v1/history", (r) =>
    r.fulfill({
      json: {
        ratings: {},
        plays: [7, 6].map((id) => ({
          id,
          target: "tv/10/2/" + id,
          name: "Northlight",
          watched: "2026-10-25T01:15:00Z",
        })),
      },
    }),
  );
  await page.route("**/api/v1/tmdb/tv/10/season/2?*", (r) => {
    calls++;
    return r.fulfill({
      json: {
        episodes: Array.from({ length: 8 }, (_, i) => ({
          episode_number: i + 1,
          name: "Story " + (i + 1),
        })),
      },
    });
  });
  await page.goto("/history?month=2026-10");
  await expect(page.getByText("S02E06 · Story 6")).toBeVisible();
  expect(calls).toBe(1);
  await page.getByText("S02E07 · Story 7").click();
  await expect(page).toHaveURL(/tv\/10\?season=2&episode=7/);
  await expect(page.locator(".episode-row:focus")).toContainText("7. Story 7");
  await expect(page.locator(".episode-row:focus")).toBeInViewport();
});
test("seen filters follow episodes, preserve paging, and exclude people from filtered searches", async ({
  page,
}) => {
  await page.route("**/api/v1/history", (r) =>
    r.fulfill({
      json: {
        ratings: {},
        plays: [
          {
            id: 1,
            target: "tv/10/2/1",
            name: "Northlight",
            watched: "2026-10-25T01:15:00Z",
          },
        ],
      },
    }),
  );
  await page.route("**/api/v1/tmdb/browse?*", (r) =>
    r.fulfill({
      json: { results: [show, { id: 20, name: "Other" }], total_pages: 2 },
    }),
  );
  await page.goto("/discover?kind=tv");
  await page.getByLabel("Watch status").selectOption("seen");
  await expect(page.locator(".card b")).toHaveText(["Northlight"]);
  await page.getByRole("link", { name: "Next page" }).click();
  await expect(page.getByLabel("Watch status")).toHaveValue("seen");
  await page.getByLabel("Watch status").selectOption("unseen");
  await expect(page.locator(".card b")).toHaveText(["Other"]);
  await expect(page.getByText("Page 1 of 2")).toBeVisible();
  await page.goto("/search?q=paper");
  await page.getByLabel("Watch status").selectOption("unseen");
  await expect(page.locator(".card b")).toHaveText(["Paper Sun"]);
  await expect(page.getByText("Léa Winter")).toHaveCount(0);
  await page.getByLabel("Watch status").selectOption("seen");
  await expect(page.getByText("No matches in these results.")).toBeVisible();
});

test("global bilingual search submits from detail pages with alternate titles and people", async ({
  page,
}) => {
  await page.route("**/api/v1/tmdb/search?*", (r) => {
    const params = new URL(r.request().url()).searchParams;
    expect(params.get("bilingual")).toBe("1");
    expect(params.get("q")).toBe("Papiersonne");
    return r.fulfill({
      json: {
        results: [
          { ...film, alternate_title: "Papiersonne" },
          { ...director, media_type: "person" },
        ],
      },
    });
  });
  await page.goto("/movie/10");
  await expect(page.getByRole("heading", { name: "Paper Sun" })).toBeVisible();
  await page.keyboard.press("/");
  const input = page.getByRole("searchbox", { name: "Search catalogue" });
  await expect(input).toBeFocused();
  await input.fill("Papiersonne");
  await input.press("Enter");
  await expect(page.locator(".card b")).toHaveText("Paper Sun");
  await expect(page.locator(".card small").first()).toHaveText("Papiersonne");
  await page.getByText("Léa Winter").click();
  await expect(page.getByRole("heading", { name: "Directing" })).toBeVisible();
});

test("German back button stays on artwork below search and cached notices", async ({
  page,
}) => {
  await page.addInitScript(() => localStorage.setItem("caramel.ui", "de"));
  await page.goto("/search?q=paper");
  await page.getByText("Paper Sun", { exact: true }).first().click();
  const back = page.getByRole("button", { name: "Zurück", exact: true });
  await expect(page.locator(".cinema")).toBeVisible();
  const bounds = await back.boundingBox();
  for (const selector of [
    ".global-search",
    ".detail-page > small[role=status]",
  ]) {
    const box = await page.locator(selector).boundingBox();
    expect(bounds!.y).toBeGreaterThanOrEqual(box!.y + box!.height);
  }
  await page.getByRole("searchbox").click();
  await expect(page.getByRole("searchbox")).toBeFocused();
  await back.click();
  await expect(page).toHaveURL(/search\?q=paper/);
});

test("only explicit checks contact Popcorn and only confirmation requests an episode", async ({
  page,
}) => {
  const checks: unknown[] = [];
  const sends: unknown[] = [];
  await page.route("**/api/v1/popcorn/requests**", (r) => {
    const req = r.request();
    if (req.method() === "GET")
      return r.fulfill({
        json: [
          {
            kind: "tv",
            tmdbId: 10,
            title: "Northlight",
            seasons: [2],
            episode: 1,
            status: "pending",
          },
        ],
      });
    if (req.url().endsWith("/check")) {
      checks.push(req.postDataJSON());
      return r.fulfill({
        json: {
          state: "available",
          quality: "1080p",
          autoApprove: false,
          receipt: "one-use",
        },
      });
    }
    sends.push(req.postDataJSON());
    return r.fulfill({ json: { status: "pending" } });
  });
  await page.goto("/tv/10");
  const select = page.getByRole("combobox", { name: "Season" });
  await select.selectOption("1");
  await select.selectOption("2");
  await expect(page.getByText(/Keeper/)).toBeVisible();
  expect(checks).toEqual([]);
  await page.getByText("Request season pack").click();
  const dialog = page.getByRole("dialog");
  await dialog.getByText("Cancel").click();
  await page.getByText("Request episode").click();
  await expect(dialog).toContainText("Northlight · S2E1");
  await expect(dialog).toContainText("1080p");
  expect(checks).toEqual(
    [0, 1].map((episode) => ({
      kind: "tv",
      title: "Northlight",
      tmdbId: 10,
      season: 2,
      episode,
    })),
  );
  expect(sends).toEqual([]);
  await dialog.getByText("Confirm request").click();
  await expect(dialog).toContainText("Awaiting approval");
  expect(sends).toEqual([{ receipt: "one-use" }]);
  await dialog.getByText("My requests").click();
  await expect(page.getByRole("link", { name: /Northlight/ })).toHaveAttribute(
    "href",
    "/tv/10?season=2&episode=1",
  );
});

test("primary pages share the same content edges", async ({ page }) => {
  const { width, height } = page.viewportSize()!;
  if (width === 1440) await page.setViewportSize({ width: 2200, height });
  let edges: number[] | undefined;
  for (const [path, selector] of [
    ["/", "header.home-header"],
    ["/discover", "header.row"],
    ["/saved", "header.row"],
    ["/history", "header.row"],
    ["/settings", ".preferences"],
    ["/movie/10", ".cinema"],
    ["/tv/10", ".guide"],
    ["/popcorn", ".popcorn-settings"],
    ["/trakt", ".settings.trakt"],
  ]) {
    await page.goto(path);
    const box = (await page.locator(selector).first().boundingBox())!;
    edges ??= [box.x, box.width];
    expect([box.x, box.width], path).toEqual(edges);
    expect(
      await page.evaluate(
        () => document.documentElement.scrollWidth <= innerWidth,
      ),
      path,
    ).toBe(true);
  }
});

test("German search cooldown still allows explicit episode confirmation", async ({
  page,
}) => {
  await page.addInitScript(() => localStorage.setItem("caramel.ui", "de"));
  await page.clock.install();
  let checks = 0,
    sends = 0;
  await page.route("**/api/v1/popcorn/requests**", (r) => {
    const req = r.request();
    if (req.url().endsWith("/check")) {
      checks++;
      expect(req.postDataJSON()).toMatchObject({
        kind: "tv",
        tmdbId: 10,
        season: 2,
        episode: 1,
      });
      return r.fulfill({
        json: {
          state: "busy",
          partial: true,
          retryAfter: 1611,
          autoApprove: false,
          receipt: "busy-episode",
        },
      });
    }
    sends++;
    expect(req.postDataJSON()).toEqual({ receipt: "busy-episode" });
    return r.fulfill({ json: { status: "pending" } });
  });
  await page.goto("/tv/10?season=2&episode=1");
  await page.getByText("Folge anfragen").click();
  const dialog = page.getByRole("dialog");
  await expect(dialog).toContainText("26 Min.");
  await expect(dialog).toContainText("freigegeben");
  await page.clock.fastForward(61000);
  await expect(dialog).toContainText("25 Min.");
  expect(checks).toBe(1);
  expect(sends).toBe(0);
  await dialog.getByText("Trotzdem anfragen").click();
  await expect(dialog).toContainText("Wartet auf Freigabe");
  expect(sends).toBe(1);
});

test("movie mixer combines picks and keeps them when returning from a result", async ({ page }) => {
  await page.route("**/api/v1/tmdb/search?kind=movie**", route => {
    const term = new URL(route.request().url()).searchParams.get("q");
    return route.fulfill({ json: { results: [term === "sun" ? film : { ...film, id: 11, title: "Rain" }] } });
  });
  await page.route("**/api/v1/tmdb/mix?**", route => {
    const ids = new URL(route.request().url()).searchParams.get("ids");
    return route.fulfill({ json: { results: [{ ...film, id: 12, title: "Moon", reason: ids === "10,11" ? "Like Paper Sun + Rain" : "Like Paper Sun" }] } });
  });
  await page.route("**/api/v1/tmdb/movie/12?**", route =>
    route.fulfill({ json: { ...film, id: 12, title: "Moon" } }));
  await page.goto("/discover");
  await page.getByRole("link", { name: /Movie mixer/ }).click();
  const search = page.getByRole("searchbox", { name: "Add a movie" });
  await search.fill("sun");
  await page.getByRole("button", { name: /Paper Sun 2026/ }).click();
  await search.fill("rain");
  await page.getByRole("button", { name: /Rain 2026/ }).click();
  const result = page.getByRole("link", { name: /Like Paper Sun \+ Rain/ });
  await result.click();
  await expect(page).toHaveURL(/movie\/12/);
  await page.goBack();
  await expect(result).toBeVisible();
  await page.getByRole("button", { name: "Remove Rain" }).click();
  await expect(result).toHaveCount(0);
  await expect(page.getByRole("link", { name: /Like Paper Sun/ })).toBeVisible();
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true);
});

test("inherited catalogue language leaves interface and region alone", async ({ page }) => {
  await page.addInitScript(() => {
    localStorage.setItem("caramel.ui", "en");
    localStorage.setItem("tmdb.language", "en-US");
    localStorage.setItem("tmdb.region", "AT");
    localStorage.setItem("tmdb.zone", "Europe/Vienna");
  });
  await page.route("**/api/v1/catalog", (route) => route.fulfill({ json: {
    provider: "tmdb",
    profile: { id: "user-3", name: "Viewer" },
    preferences: { language: "de-DE" },
  } }));
  await page.goto("/");
  await expect(page.getByText("Papiersonne").first()).toBeVisible();
  await page.getByRole("link", { name: "Settings" }).click();
  await expect(page.getByLabel("Interface language")).toHaveValue("en");
  await expect(page.getByLabel("Catalogue language")).toHaveValue("de-DE");
  await expect(page.getByLabel("Movie release region")).toHaveValue("AT");
  await expect(page.getByLabel("Time zone")).toHaveValue("Europe/Vienna");
});
