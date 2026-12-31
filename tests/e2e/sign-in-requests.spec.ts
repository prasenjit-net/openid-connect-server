import { expect, test } from "@playwright/test";
import { AdminClient, type ClientView } from "../fixtures/admin-client";
import { ADMIN_STORAGE_STATE_PATH, BASE_URL, RELYING_PARTY_REDIRECT_URI, RUN_ID } from "../fixtures/constants";
import { buildAuthorizeUrl, currentQueryParam, fillLoginForm } from "../fixtures/oidc-flow";
import { generatePKCE, randomState } from "../fixtures/pkce";
import { mockRelyingParty } from "../fixtures/relying-party";

test.describe("sign-in requests in the console", () => {
  let admin: AdminClient;
  let client: ClientView;
  const clientName = `Sign-in Requests RP ${RUN_ID}`;
  const email = `sign-in-requests-${RUN_ID}@example.test`;
  const password = "a very real end user password";

  test.beforeAll(async () => {
    admin = await AdminClient.create();
    await admin.createUser({ name: "Requests User", email, password });
    client = await admin.createClient({ client_name: clientName, redirect_uris: [RELYING_PARTY_REDIRECT_URI], token_endpoint_auth_method: "none" });
  });
  test.afterAll(async () => { await admin.dispose(); });

  test("an administrator follows a request to its end and into the audit log, and cancels one that waits", async ({ page, request, browser }) => {
    await mockRelyingParty(page);
    const context = await browser.newContext({ storageState: ADMIN_STORAGE_STATE_PATH });
    try {
      const console = await context.newPage();
      const newest = console.getByRole("list", { name: "Sign-in requests" }).getByRole("listitem").first();
      const expectNewest = async (...texts: string[]) => {
        await console.goto(`${BASE_URL}/activity/sign-in-requests?q=${encodeURIComponent(client.client_id)}`);
        for (const text of texts) await expect(newest).toContainText(text);
      };
      const { verifier, challenge } = generatePKCE();
      const authorize = (prompt?: string) => page.goto(buildAuthorizeUrl({ clientId: client.client_id, redirectUri: RELYING_PARTY_REDIRECT_URI, state: randomState(), nonce: randomState(), codeChallenge: challenge, prompt }));

      await authorize();
      await page.waitForURL(/\/login\?/);
      await expectNewest(`Someone to ${clientName}`, "waiting for sign-in");

      await fillLoginForm(page, email, password);
      await page.getByRole("switch", { name: /email/i }).uncheck();
      await expectNewest(`Requests User to ${clientName}`, "waiting for approval");

      await page.getByRole("button", { name: "Approve" }).click();
      await page.waitForURL(`${RELYING_PARTY_REDIRECT_URI}?*`);
      await expectNewest("waiting for the app");

      const exchange = await request.post(`${BASE_URL}/token`, { form: { grant_type: "authorization_code", client_id: client.client_id, code: currentQueryParam(page, "code")!, redirect_uri: RELYING_PARTY_REDIRECT_URI, code_verifier: verifier } });
      expect(exchange.status(), await exchange.text()).toBe(200);
      await expectNewest("signed in", `${clientName} got openid and profile. They declined email.`);
      // The request led to a code and the code to a token, which the person's consent allowed.
      await newest.getByText("Details").click();
      await newest.getByRole("link", { name: "The request and what it led to" }).click();
      for (const kind of ["Sign-in request", "Authorization code", "Access token"]) await expect(console.getByRole("button", { name: kind, exact: true })).toBeVisible();
      await expect(console.getByRole("button", { name: "Sign-in request", exact: true, expanded: true })).toBeVisible();
      await console.getByRole("button", { name: "Access token", exact: true }).click();
      await expect(console.getByRole("definition").first()).toHaveText("Sign-in requestAuthorization codeConsent");

      // The audit log keeps the approval for longer, and leads to the browser in which it was given.
      await console.goto(`${BASE_URL}/activity/sign-in-requests`);
      await console.getByRole("link", { name: "approvals" }).click();
      const approval = console.getByRole("row", { name: new RegExp(`Consent given.*${email}.*${clientName}`) });
      await expect(approval).toContainText("scopes: openid, profile; declined: email");
      await approval.getByRole("link", { name: "View session" }).click();
      const session = console.getByRole("list", { name: "Sessions" }).getByRole("listitem").first();
      await expect(session).toContainText("Requests User");
      await expect(session).toContainText(clientName);

      await authorize("consent");
      await expect(page.getByRole("button", { name: "Approve" })).toBeVisible();
      await expectNewest("waiting for approval");
      await newest.getByRole("button", { name: "Cancel" }).click();
      await console.getByRole("dialog", { name: "Cancel this request?" }).getByRole("button", { name: "Cancel request" }).click();
      await expect(newest).toContainText("cancelled");
      await page.getByRole("button", { name: "Approve" }).click();
      await expect(page.getByText("This sign-in request is no longer valid.")).toBeVisible();
    } finally { await context.close(); }
  });
});
