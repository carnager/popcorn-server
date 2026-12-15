import { test, expect } from "@playwright/test";
import { createServer, request } from "node:http";
import { once } from "node:events";

test("stripped proxy prefix preserves login, deep links and navigation", async ({
  page,
  request: api,
}, info) => {
  const name = "proxy" + info.project.name;
  const password = "a fictional test passphrase";
  const signup = await api.post("http://127.0.0.1:18099/api/v1/register", {
    data: { name, password },
  });
  expect(signup.status()).toBe(204);
  const escaped: string[] = [];
  const proxy = createServer((req, res) => {
    if (!req.url?.startsWith("/caramel/")) {
      escaped.push(req.url!);
      res.writeHead(404).end();
      return;
    }
    const upstream = request(
      {
        host: "127.0.0.1",
        port: 18099,
        path: req.url.slice("/caramel".length),
        method: req.method,
        headers: { ...req.headers, "x-forwarded-proto": "http" },
      },
      (response) => {
        res.writeHead(response.statusCode!, response.headers);
        response.pipe(res);
      },
    );
    req.pipe(upstream);
  });
  proxy.listen(0, "127.0.0.1");
  await once(proxy, "listening");
  try {
    const address = proxy.address();
    if (!address || typeof address === "string") throw Error();
    const base = "http://127.0.0.1:" + address.port + "/caramel";
    await page.goto(base + "/settings");
    await expect(page.getByText("Create a local account")).toHaveCount(0);
    await page.getByLabel("Account name").fill(name);
    await page.getByLabel("Password").fill(password);
    const history = page.waitForResponse(base + "/api/v1/history");
    await page.getByRole("button", { name: "Sign in" }).click();
    const response = await history;
    expect(response.status()).toBe(200);
    expect(await response.json()).toMatchObject({ plays: [], ratings: {} });
    await expect(
      page.getByRole("heading", { name: "Settings", exact: true }),
    ).toBeVisible();
    const trakt = page.getByRole("link", { name: "Trakt", exact: true });
    await expect(trakt).toHaveAttribute("href", "/caramel/trakt");
    await trakt.click();
    await expect(page).toHaveURL(base + "/trakt");
    await page.reload();
    await expect(
      page.getByRole("heading", { name: "Trakt", exact: true }),
    ).toBeVisible();
    expect(escaped).toEqual([]);
  } finally {
    proxy.close();
  }
});
