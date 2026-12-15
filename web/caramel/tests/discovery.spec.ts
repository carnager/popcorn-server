import { test, expect } from "@playwright/test";
test.beforeEach(async ({ page }) => {
  await page.request.delete("/api/v1/wishlist/movie/3");
});
test("follow the director, save, return and reload", async ({ page }, info) => {
  await page.goto("/");
  const mobile = info.project.name !== "1440";
  const activate = async (text: string) => {
    const el = page.locator("a,button").filter({ hasText: text }).first();
    if (mobile) await el.tap();
    else await el.press("Enter");
  };
  await expect(page.getByText("View series")).toBeVisible();
  if (mobile) await activate("Search");
  else await page.keyboard.press("/");
  const field = page.getByRole("searchbox");
  await expect(field).toBeFocused();
  await field.fill("red");
  await activate("Movies");
  await activate("Red Horizon");
  await activate("Léa Winter");
  await activate("Midnight Line");
  await page.getByRole("button", { name: "Save Midnight Line" }).press("Enter");
  await expect(
    page.getByRole("button", { name: "Remove Midnight Line" }),
  ).toBeVisible();
  for (const id of ["directormovie/3", "director", "gridmovie/1"]) {
    await page.goBack();
    await expect(page.locator('[id="' + id + '"]')).toBeFocused();
  }
  await expect(field).toHaveValue("red");
  await expect(page.getByRole("button", { name: "Movies" })).toHaveAttribute(
    "aria-pressed",
    "true",
  );
  await activate("Saved");
  await page.reload();
  await expect(page.getByText("Midnight Line")).toBeVisible();
  const card = page.locator("article.card").filter({ hasText: "Midnight Line" });
  await expect(card.locator(".mark-watchlist")).toHaveCount(1);
  if (mobile) {
    await expect(card.locator(".card-actions")).toHaveCSS("opacity", "1");
    const poster = await card.locator(".art").boundingBox();
    const pin = await card.locator(".pin").boundingBox();
    expect(poster!.y + poster!.height - pin!.y - pin!.height).toBeCloseTo(10, 0);
  }
  await page.getByRole("button", { name: "Remove Midnight Line" }).click();
  await expect(page.getByText(/Nothing saved/)).toBeVisible();
});
test("season guide and explicit simulation stay local", async ({ page }) => {
  const requests: string[] = [];
  page.on("request", (r) => {
    if (
      r.url().includes("/api/") ||
      !r.url().startsWith("http://127.0.0.1:18098/")
    )
      requests.push(new URL(r.url()).pathname);
  });
  await page.goto("/tv/1");
  await page.getByText("Season 1", { exact: true }).click();
  await expect(page.getByText("3 of 3 watched")).toBeVisible();
  await page.getByText("Season 2", { exact: true }).click();
  await page.reload();
  await expect(page.getByText("1 of 4 watched")).toBeVisible();
  await page.getByLabel("Simulate Popcorn requests").check();
  await page.getByText("Preview season pack").click();
  await expect(page.getByRole("dialog")).toContainText(
    "Season 2 · Full season pack",
  );
  await page.getByText("Cancel").click();
  await page.getByText("Preview E3").click();
  await page.getByText("Confirm simulation").click();
  await expect(page.getByRole("status")).toContainText(
    "Season 2 · Episode 3 — Low water",
  );
  expect(requests.sort()).toEqual([
    "/api/v1/catalog",
    "/api/v1/catalog",
    "/api/v1/wishlist",
    "/api/v1/wishlist",
  ]);
});
test("fallback, empty search, scroll restoration and skip", async ({
  page,
}) => {
  await page.route("**/red.webp", (r) => r.abort());
  await page.goto("/search");
  await expect(
    page.locator(".art strong").getByText("Red Horizon"),
  ).toBeVisible();
  const field = page.getByRole("searchbox");
  await field.fill("no such movie");
  await expect(page.getByText(/No matches/)).toBeVisible();
  await field.fill("lea");
  await expect(page.getByText("Léa Winter")).toBeVisible();
  await field.clear();
  const card = page.locator('[id="gridmovie/8"]');
  await card.scrollIntoViewIfNeeded();
  const y = await page.evaluate(() => scrollY);
  await card.click();
  await expect(
    page.getByRole("heading", { name: /Der unwahrscheinliche/ }),
  ).toBeVisible();
  expect(
    await page.evaluate(
      () => document.documentElement.scrollWidth <= innerWidth,
    ),
  ).toBe(true);
  await page.goBack();
  await expect(card).toBeFocused();
  expect(await page.evaluate(() => scrollY)).toBe(y);
  await page.getByText("Discover", { exact: true }).click();
  await page.getByText("Skip", { exact: true }).click();
  await expect(
    page.getByRole("heading", { name: "Still Water" }),
  ).toBeVisible();
  await page.getByText("Undo skip").click();
  await expect(
    page.getByRole("heading", { name: "Red Horizon" }),
  ).toBeVisible();
});
test("demo language switch keeps navigation functional", async ({ page }) => {
  await page.goto("/");
  await page.getByRole("link", { name: "Settings" }).click();
  await page.getByLabel("Interface language").selectOption("de");
  await page.getByText("Apply settings").click();
  await page.getByRole("link", { name: "Suche", exact: true }).click();
  await page.getByRole("searchbox").fill("Red Horizon");
  await page.getByRole("button", { name: "Filme", exact: true }).click();
  await page.getByText("Red Horizon", { exact: true }).click();
  await expect(page.getByRole("heading", { name: "Handlung" })).toBeVisible();
  await page.getByRole("button", { name: "Zurück" }).click();
  await expect(page.getByRole("searchbox")).toHaveValue("Red Horizon");
});
