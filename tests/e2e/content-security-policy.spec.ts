import http from "node:http";
import type { AddressInfo } from "node:net";
import { expect, test, type Page } from "@playwright/test";
import { AdminClient, type ClientView } from "../fixtures/admin-client";
import { ADMIN_EMAIL, ADMIN_PASSWORD, ADMIN_STORAGE_STATE_PATH, RUN_ID } from "../fixtures/constants";
import { buildAuthorizeUrl, fillLoginForm } from "../fixtures/oidc-flow";
import { generatePKCE, randomState } from "../fixtures/pkce";

/** Collects every policy error the browser reports, across navigations. */
function policyErrors(page: Page): string[] {
  const errors: string[] = [];
  page.on("console", (message) => {
    if (/content security policy/i.test(message.text())) errors.push(`${page.url()}: ${message.text()}`);
  });
  return errors;
}

test.describe("content security policy", () => {
  let admin: AdminClient;
  let client: ClientView;
  let callback: http.Server;
  let redirectUri: string;
  let received: URLSearchParams[];

  test.beforeAll(async () => {
    // A real server, because mocked routes don't follow redirects. Like many
    // applications it sends the browser to another origin after the callback,
    // and Chromium applies form-action to that redirect too.
    callback = http.createServer((req, res) => {
      if (req.method !== "POST") {
        res.writeHead(200, { "Content-Type": "text/html" }).end("<h1>Signed in</h1>");
        return;
      }
      let body = "";
      req.on("data", (chunk) => { body += chunk; });
      req.on("end", () => {
        received.push(new URLSearchParams(body));
        const { port } = callback.address() as AddressInfo;
        res.writeHead(303, { Location: `http://localhost:${port}/home` }).end();
      });
    });
    await new Promise<void>((resolve) => callback.listen(0, resolve));
    redirectUri = `http://127.0.0.1:${(callback.address() as AddressInfo).port}/callback?tenant=one`;
    admin = await AdminClient.create();
    client = await admin.createClient({
      client_name: `CSP RP ${RUN_ID}`,
      redirect_uris: [redirectUri],
      token_endpoint_auth_method: "none",
    });
  });

  test.beforeEach(() => { received = []; });

  test.afterAll(async () => {
    if (client) await admin.deleteClient(client.client_id);
    await admin?.dispose();
    callback.closeAllConnections();
    await new Promise((resolve) => callback.close(resolve));
  });

  const authorizeUrl = (state: string, prompt?: string) =>
    `${buildAuthorizeUrl({ clientId: client.client_id, redirectUri, state, nonce: randomState(), codeChallenge: generatePKCE().challenge, prompt })}&response_mode=form_post`;

  test("form_post responses are delivered from the consent screen and from a silent sign-in", async ({ page }) => {
    const errors = policyErrors(page);
    const first = randomState();
    await page.goto(authorizeUrl(first));
    await page.waitForURL(/\/login\?/);
    await fillLoginForm(page, ADMIN_EMAIL, ADMIN_PASSWORD);
    await page.getByRole("button", { name: "Approve" }).click();
    await expect(page.getByRole("heading", { name: "Signed in" })).toBeVisible();
    expect(received[0].get("state")).toBe(first);
    expect(received[0].get("code")).toBeTruthy();

    // Consent now exists, so the server renders the form_post page itself.
    const second = randomState();
    await page.goto(authorizeUrl(second, "none"));
    await expect(page.getByRole("heading", { name: "Signed in" })).toBeVisible();
    expect(received).toHaveLength(2);
    expect(received[1].get("state")).toBe(second);
    expect(received[1].get("code")).toBeTruthy();
    expect(errors).toEqual([]);
  });

  test("the sign-in error page loads without policy errors", async ({ page }) => {
    const errors = policyErrors(page);
    const response = await page.goto("/authorize?client_id=unknown");
    expect(response?.headers()["content-security-policy"]).toContain("default-src 'none'");
    await expect(page.getByRole("heading", { name: "This sign-in request cannot be completed" })).toBeVisible();
    expect(await page.locator("img").evaluate((img: HTMLImageElement) => img.naturalWidth)).toBeGreaterThan(0);
    expect(errors).toEqual([]);
  });

  test.describe("administration", () => {
    test.use({ storageState: ADMIN_STORAGE_STATE_PATH, colorScheme: "dark" });

    test("every screen loads without policy errors and injected scripts are blocked", async ({ page }) => {
      const errors = policyErrors(page);
      const response = await page.goto("/");
      expect(response?.headers()["content-security-policy"]).toContain("script-src 'self' 'sha256-");
      // Set only by the inline theme script or, later, by React.
      await expect(page.locator("html")).toHaveAttribute("data-theme", "dark");

      const links = await page.locator("nav a[href^='/']").evaluateAll((all) => all.map((a) => a.getAttribute("href")!));
      expect(links.length).toBeGreaterThan(3);
      for (const path of [...new Set([...links, "/clients/new", `/clients/${client.client_id}`, "/users/new"])]) {
        await page.goto(path);
        await page.waitForLoadState("networkidle");
      }
      expect(errors).toEqual([]);

      await page.evaluate(() => {
        const script = document.createElement("script");
        script.textContent = "window.injected = true";
        document.body.append(script);
      });
      expect(await page.evaluate(() => "injected" in window)).toBe(false);
      expect(errors).toHaveLength(1);
    });
  });
});
