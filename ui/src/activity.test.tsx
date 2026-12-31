import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { createMemoryHistory, createRouter, RouterProvider } from "@tanstack/react-router";
import { act, render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { AuthProvider } from "./context/AuthContext";
import { ToastProvider } from "./context/ToastContext";
import { api, ApiError, type User } from "./lib/api";
import type { Access, ActivityOverview, ActivityRecord, RevocationPreview } from "./lib/activity";
import { activityPages } from "./lib/pages";
import { router } from "./router";

vi.mock("./context/ConfigContext", () => ({ useConfig: () => ({ ui: { appName: "Test App", defaultTheme: "auto" }, version: "1", startedAtMs: 0 }) }));
vi.mock("./context/ThemeContext", () => ({ useTheme: () => ({ mode: "light", setMode: vi.fn() }) }));
const admin: User = { id: "admin", name: "Admin", email: "admin@example.com", role: "admin", active: true, createdAt: "2026-01-01", updatedAt: "2026-01-01" };
const record: ActivityRecord = { id: "safe-record-id", kind: "tokens", status: "active", clientId: "portal", clientName: "Portal", userId: "alice", userEmail: "alice@example.com", scopes: ["openid", "profile"], createdAt: "2026-09-16T12:00:00Z", expiresAt: "2026-09-16T13:00:00Z", canRevoke: true };
const counts = { total: 12, active: 8, revoked: 2, expired: 1, completed: 1, refused: 0, consumed: 0 };
const overview: ActivityOverview = { generatedAt: "2026-09-16T12:00:00Z", protocolEnabled: true, users: 5, clients: 3, counts: { transactions: counts, codes: counts, tokens: counts, consents: counts, refresh: counts }, recent: [record] };
const revocable = (kind: ActivityRecord["kind"], id: string, more: Partial<ActivityRecord> = {}): ActivityRecord => ({ ...record, kind, id, ...more });
const inDays = (days: number) => new Date(Date.now() + days * 86_400_000).toISOString();
const access: Access = {
 id: "access-1", clientId: "portal", clientName: "Portal", userId: "alice", userName: "Alice", userEmail: "alice@example.com", active: true, lastAt: "2026-09-16T12:00:00Z",
 approval: revocable("consents", "c1", { expiresAt: null }),
 session: { id: "s1", device: "Mozilla/5.0 (Windows NT 10.0; Win64; x64; rv:146.0) Gecko/20100101 Firefox/146.0", startedAt: "2026-09-16T12:00:00Z", expiresAt: inDays(0.3) }, sessions: 2,
 refresh: [revocable("refresh", "f1", { absoluteExpiry: inDays(20), idleExpiry: inDays(7), renewed: 2, renewedAt: "2026-09-16T12:30:00Z" })],
 tokens: 3, token: revocable("tokens", "t1", { expiresAt: inDays(0.001) }),
};
const ended: Access = { ...access, active: false, sessions: 0, session: { ...access.session!, endedAt: "2026-09-16T15:00:00Z", reason: "access_revoked", endedBy: { kind: "user", id: "ines", name: "Ines" } }, approval: { ...access.approval!, status: "revoked" }, refresh: [], tokens: 0, token: undefined };
const listOf = (...access: Access[]) => ({ access, total: access.length, page: 1, pageSize: 10, refreshEnabled: true });
/** The details of the chosen access, as "label: text". */
const facts = () => screen.getAllByRole("term").map(term => `${term.textContent}: ${term.nextElementSibling?.textContent}`);
/** Waits until the last request for records has these filters, and no others. */
const askedFor = (filters: object) => waitFor(() => expect(api.records).toHaveBeenLastCalledWith({ kind: "", q: "", status: "", grantType: "", audience: "", page: 1, ...filters }, expect.any(AbortSignal)));
function setup(path: string) {
 const cache = new QueryClient({ defaultOptions: { queries: { retry: false } } });
 const testRouter = createRouter({ routeTree: router.routeTree, history: createMemoryHistory({ initialEntries: [path] }) });
 render(<QueryClientProvider client={cache}><ToastProvider><AuthProvider><RouterProvider router={testRouter} /></AuthProvider></ToastProvider></QueryClientProvider>);
 return { cache, testRouter };
}
beforeEach(() => {
 vi.spyOn(api, "session").mockResolvedValue({ user: admin, csrfToken: "csrf", expiresAt: new Date(Date.now() + 3600000).toISOString() });
 vi.spyOn(api, "records").mockImplementation(async ({ kind, page }) => ({ records: [{ ...record, kind: kind || "tokens" }], total: 11, page, pageSize: 10 }));
 vi.spyOn(api, "activityOverview").mockResolvedValue(overview);
 vi.spyOn(api, "revokeActivity").mockResolvedValue(undefined);
 vi.spyOn(api, "previewRevocation").mockImplementation(async (kind, id) => ({ ends: [{ ...record, kind: kind as ActivityRecord["kind"], id }], appSessions: 0 }));
 vi.spyOn(api, "access").mockResolvedValue(listOf(access));
 vi.spyOn(api, "clientsInUse").mockResolvedValue({ clients: [{ clientId: "portal", clientName: "Portal", tokens: 8, people: 2 }] });
 vi.spyOn(api, "signInHistory").mockResolvedValue({ from: "2026-09-15T13:00:00Z", succeeded: [...Array(23).fill(0), 1200], failed: [3, ...Array(23).fill(0)] });
});
describe("admin activity monitoring", () => {
 it.each(["/activity", "/activity/unknown", ...activityPages.map(page => page.to)])("keeps %s from regular users, asks the server nothing and hides the menu", async path => {
  const request = vi.spyOn(globalThis, "fetch");
  const sessions = vi.spyOn(api, "sessions"), tokens = vi.spyOn(api, "registrationTokens");
  vi.mocked(api.session).mockResolvedValue({ user: { ...admin, role: "user" }, csrfToken: "csrf", expiresAt: new Date(Date.now() + 3600000).toISOString() });
  setup(path);
  expect(await screen.findByRole("heading", { name: "Access denied" })).toBeInTheDocument();
  for (const call of [request, sessions, tokens, api.records, api.access, api.activityOverview]) expect(call).not.toHaveBeenCalled();
  expect(within(screen.getByRole("navigation")).queryByRole("button", { name: "Activity" })).not.toBeInTheDocument();
  expect(within(screen.getByRole("navigation")).getAllByRole("link")).toHaveLength(2);
 });
 it("shows overview counts and links to records", async () => {
  setup("/");
  expect(await screen.findByText("5 users")).toBeInTheDocument();
  expect(screen.getByText("3 clients")).toBeInTheDocument();
  expect(await screen.findByRole("img", { name: /1200 succeeded and 3 failed. Most failures, 3, came in the hour from/ })).toBeInTheDocument();
  // Each count opens the records that it counts.
  const from = encodeURIComponent("2026-09-15T13:00:00Z");
  expect(screen.getByRole("link", { name: "1,200 sign-ins in 24 hours" })).toHaveAttribute("href", `/audit?action=user.sign_in&result=success&from=${from}`);
  expect(screen.getByRole("link", { name: "3 failed" })).toHaveAttribute("href", `/audit?action=user.sign_in&result=failure&from=${from}`);
  expect(screen.getByRole("link", { name: /open sessions/ })).toHaveAttribute("href", "/activity/sessions?status=active");
  expect(await screen.findByRole("link", { name: /Alice Portal/ })).toHaveAttribute("href", "/activity/access?q=alice%40example.com+Portal&show=all&id=access-1");
  expect(vi.mocked(api.access).mock.calls[0][0]).toEqual({ subject: "user", show: "all" }); // no services
  expect(screen.getByText("Nothing right now.")).toBeInTheDocument();
  await userEvent.click(screen.getByRole("link", { name: /8 live access tokens/ }));
  expect(await screen.findByLabelText("Status")).toHaveValue("active");
  expect(api.records).toHaveBeenCalledWith({ kind: "tokens", q: "", status: "active", grantType: "", audience: "", page: 1 }, expect.any(AbortSignal));
 });
 it("keeps the filters of the records in the address, so that Back and shared links show the same ones", async () => {
  const { testRouter: { history } } = setup("/activity/records?kind=tokens&q=42&grantType=client_credentials&page=2");
  await askedFor({ kind: "tokens", q: "42", grantType: "client_credentials", page: 2 });
  const search = await screen.findByLabelText("Search records");
  expect(search).toHaveValue("42");
  expect(screen.getByLabelText("Grant type")).toHaveValue("client_credentials");
  await userEvent.clear(search);
  await userEvent.type(search, "Alice");
  await askedFor({ kind: "tokens", q: "Alice", grantType: "client_credentials" });
  await userEvent.click(await screen.findByRole("button", { name: "Next" }));
  await askedFor({ kind: "tokens", q: "Alice", grantType: "client_credentials", page: 2 });
  expect(history.location.search).toBe("?kind=tokens&q=Alice&grantType=client_credentials&page=2");
  expect(await screen.findByText("11 records · Page 2 of 2")).toBeInTheDocument();
  act(() => history.back());
  await askedFor({ kind: "tokens", q: "Alice", grantType: "client_credentials" });
  await userEvent.click(screen.getByRole("link", { name: "All records" }));
  await askedFor({});
  expect(search).toHaveValue("");
 });
 it.each(["transactions", "codes", "tokens", "consents", "refresh"])("opens the old page for %s with its filters", async kind => {
  const { testRouter: { history } } = setup(`/activity/${kind}?q=alice&status=active&grantType=password&audience=api&page=3`);
  await askedFor({ kind, q: "alice", status: "active", grantType: "password", audience: "api" });
  expect(history.location.href).toBe(`/activity/records?kind=${kind}&q=alice&status=active&grantType=password&audience=api`);
 });
 it("offers only the filters that apply to a kind of record, and drops the others", async () => {
  setup("/activity/records?q=alice");
  await askedFor({ q: "alice" });
  const choose = (label: string, value: string) => userEvent.selectOptions(screen.getByLabelText(label), value);
  const statuses = () => within(screen.getByLabelText("Status")).getAllByRole("option").map(option => option.textContent);
  expect(statuses()).toEqual(["All statuses", "active", "revoked", "expired", "completed", "refused", "consumed"]);
  expect(screen.queryByLabelText("Grant type")).not.toBeInTheDocument();
  await choose("Kind", "Access tokens");
  await choose("Grant type", "password");
  await userEvent.type(screen.getByLabelText("Audience"), "api");
  await askedFor({ kind: "tokens", q: "alice", grantType: "password", audience: "api" });
  await choose("Kind", "Sign-in requests");
  await askedFor({ kind: "transactions", q: "alice" });
  expect(statuses()).toEqual(["All statuses", "active", "revoked", "expired", "completed", "refused"]);
  await choose("Status", "refused");
  await askedFor({ kind: "transactions", q: "alice", status: "refused" });
  await choose("Kind", "Refresh tokens");
  await askedFor({ kind: "refresh", q: "alice" });
  await choose("Status", "revoked");
  await choose("Kind", "Consents");
  await askedFor({ kind: "consents", q: "alice", status: "revoked" });
 });
 it("says what a record came from and what it led to", async () => {
  vi.mocked(api.records).mockResolvedValue({ records: [
   revocable("refresh", "f1", { sessionId: "s1", ledTo: 2, cameFrom: [{ kind: "codes", id: "code-1" }, { kind: "consents", id: "consent-1" }], idleExpiry: "2026-09-23T12:00:00Z", absoluteExpiry: "2026-10-16T12:00:00Z" }),
   revocable("tokens", "t1", { idTokenExpiresAt: "2026-09-16T12:05:00Z", grantType: "client_credentials", subjectKind: "client", userId: undefined, audience: "https://api.example.test" }),
  ], total: 2, page: 1, pageSize: 10 });
  setup("/activity/records");
  await userEvent.click(await screen.findByRole("button", { name: "Refresh token" }));
  expect(facts()).toEqual(["Came from: Authorization codeConsent", "Led to: 2 records", "Browser session: View session", `Expires if not used: ${new Date("2026-09-23T12:00:00Z").toLocaleString()}`, `Expires at the latest: ${new Date("2026-10-16T12:00:00Z").toLocaleString()}`, "Record ID: f1"]);
  expect(screen.getByRole("link", { name: "View session" })).toHaveAttribute("href", "/activity/sessions?q=s1");
  expect(screen.getByRole("link", { name: "Consent" })).toHaveAttribute("href", "/activity/records?q=consent-1");
  expect(screen.getByRole("link", { name: "2 records" })).toHaveAttribute("href", "/activity/records?q=f1");
  await userEvent.click(screen.getByRole("button", { name: "Access token" })); // closes the other one
  expect(facts()).toEqual(["Came from: No other record that is still here", "Grant type: client_credentials", "Audience: https://api.example.test", `ID token: Expires ${new Date("2026-09-16T12:05:00Z").toLocaleString()}. A signed ID token cannot be revoked.`, "Record ID: t1"]);
  await userEvent.click(screen.getByRole("button", { name: "Access token", expanded: true }));
  expect(screen.queryByRole("term")).not.toBeInTheDocument();
  // Following a link opens the record that it is about.
  await userEvent.click(screen.getByRole("button", { name: "Refresh token" }));
  vi.mocked(api.records).mockResolvedValue({ records: [revocable("codes", "code-1", { ledTo: 3 }), revocable("refresh", "f1")], total: 2, page: 1, pageSize: 10 });
  await userEvent.click(screen.getByRole("link", { name: "Authorization code" }));
  expect(await screen.findByRole("button", { name: "Authorization code", expanded: true })).toBeInTheDocument();
  expect(facts()).toEqual(["Came from: No other record that is still here", "Led to: 3 records", "Record ID: code-1"]);
 });
 it("filters sessions by the address, and starts again from the menu", async () => {
  const sessions = vi.spyOn(api, "sessions").mockResolvedValue({ records: [], total: 0, page: 1, pageSize: 10 });
  setup("/activity/sessions?status=failed&q=42");
  await waitFor(() => expect(sessions).toHaveBeenLastCalledWith(true, { q: "42", status: "failed", page: 1 }, expect.any(AbortSignal)));
  await userEvent.click(screen.getByRole("link", { name: "Sessions" }));
  await waitFor(() => expect(sessions).toHaveBeenLastCalledWith(true, { q: "", status: "", page: 1 }, expect.any(AbortSignal)));
  expect(screen.getByLabelText("Search sessions")).toHaveValue("");
 });
 it("lists what needs an administrator", async () => {
  const soon = new Date(Date.now() + 5.5 * 86_400_000).toISOString();
  vi.mocked(api.activityOverview).mockResolvedValue({ ...overview, protocolEnabled: false, signingKeyExpiresAt: soon, failedLogouts: 2, tokenReuse: 3, brokenClients: ["one", "two", "three", "four", "five"].map(id => ({ id, name: `App ${id}` })) });
  setup("/");
  const list = within(await screen.findByRole("region", { name: "Needs you" }));
  expect(list.getByText("OpenID Connect is off")).toBeInTheDocument();
  expect(list.getByText("The signing key expires in 5 days")).toBeInTheDocument();
  expect(list.getAllByRole("link", { name: "Fix the client" })[0]).toHaveAttribute("href", "/clients/one?tab=setup");
  expect(list.getByText("2 more clients have the same problem")).toBeInTheDocument();
  expect(list.getByText("3 refresh tokens or codes were used twice")).toBeInTheDocument();
  expect(list.getAllByRole("link", { name: "Review" }).map(link => link.getAttribute("href"))).toEqual([
   `/audit?action=token.reuse&from=${encodeURIComponent("2026-09-15T12:00:00.000Z")}`, "/activity/sessions?status=failed",
  ]);
 });
 it("says what a person can reach through an app, how, and until when", async () => {
  const { testRouter: { history } } = setup("/activity/access");
  expect(await screen.findByRole("heading", { name: "Alice to Portal" })).toBeInTheDocument();
  expect(screen.getByRole("button", { name: /Alice\s*Portal\s*signed in and offline access/ })).toHaveAttribute("aria-pressed", "true");
  const day = (value?: string | null) => new Date(value!).toLocaleDateString();
  const [now, signedIn, offline, approval, tokens] = facts();
  expect(now).toMatch(/^Access now: has access.*unless they sign in again\.$/);
  expect(now).toContain(day(access.refresh[0].absoluteExpiry)); // the refresh token lasts longest
  expect(signedIn).toMatch(/^Signed in: Yes, since .* with Firefox on Windows, and in 1 other browser\./);
  expect(offline).toContain(`Until ${day(inDays(20))}, or ${day(inDays(7))} if the app does not use it before then.`);
  expect(offline).toContain("Renewed 2 times");
  expect(approval).toMatch(/^Approved: openid, profile/);
  expect(tokens).toMatch(/^Live tokens: 3, newest from/);
  expect(screen.getByRole("link", { name: "View tokens" })).toHaveAttribute("href", "/activity/records?kind=tokens&status=active&q=alice%40example.com+Portal");
  expect(screen.getByRole("link", { name: "View session" })).toHaveAttribute("href", "/activity/sessions?q=s1");
  expect(screen.getByRole("link", { name: "Entries in the audit log" })).toHaveAttribute("href", "/audit?q=portal+alice%40example.com");
  expect(history.location.search).toBe("");
 });
 it("shows everything that ends before ending it, and what is left after", async () => {
  vi.mocked(api.previewRevocation).mockResolvedValue({ ends: [access.approval!, access.token!, access.refresh[0], revocable("tokens", "t2")], appSessions: 1 });
  const { testRouter: { history } } = setup("/activity/access");
  await userEvent.click(await screen.findByRole("button", { name: "End all access" }));
  expect(await screen.findByText("Ends 1 consent, 2 access tokens and 1 refresh token.")).toBeInTheDocument();
  expect(screen.getByRole("group", { name: "What this ends" })).toHaveFocus();
  expect(screen.getByText(/Their session with Portal ends too/)).toBeInTheDocument();
  expect(screen.getByText(/asked to approve again/)).toBeInTheDocument();
  await userEvent.click(screen.getByRole("button", { name: "Keep it" }));
  expect(screen.queryByRole("group", { name: "What this ends" })).not.toBeInTheDocument();
  expect(api.revokeActivity).not.toHaveBeenCalled();
  await userEvent.click(screen.getByRole("button", { name: "End all access" }));
  vi.mocked(api.access).mockResolvedValue({ ...listOf({ ...access, id: "access-2", userName: "Bob" }), selected: ended });
  await userEvent.click(await screen.findByRole("button", { name: "End all 4" }));
  expect(await screen.findByText("Access ended.")).toBeInTheDocument();
  expect(vi.mocked(api.revokeActivity).mock.calls).toEqual([["access", "access-1"]]);
  // Not in the list anymore, but still shown, and not the next person.
  await waitFor(() => expect(screen.getByText("no access")).toBeInTheDocument());
  expect(screen.getByRole("heading", { name: "Alice to Portal" })).toBeInTheDocument();
  expect(facts()[1]).toMatch(/^Signed in: No\. Access withdrawn by Ines on /);
  expect(facts()[3]).toBe("Approved: Withdrawn. They are asked again next time.");
  expect(history.location.search).toBe("?id=access-1");
  expect(screen.queryByRole("button", { name: /^End|Withdraw/ })).not.toBeInTheDocument();
 });
 it("ends offline access alone", async () => {
  vi.mocked(api.previewRevocation).mockResolvedValue({ ends: [access.refresh[0]], appSessions: 0 });
  setup("/activity/access");
  await userEvent.click(await screen.findByRole("button", { name: "End offline access" }));
  expect(await screen.findByText("Ends 1 refresh token.")).toBeInTheDocument();
  expect(screen.getByText("They stay signed in to Portal.")).toBeInTheDocument();
  await userEvent.click(screen.getByRole("button", { name: "End it" }));
  expect(await screen.findByText("Access ended.")).toBeInTheDocument();
  expect(vi.mocked(api.revokeActivity).mock.calls).toEqual([["offline", "access-1"]]);
 });
 it("cannot end access that has ended meanwhile", async () => {
  vi.mocked(api.previewRevocation).mockRejectedValue(new ApiError("ACTIVITY_NOT_ACTIVE", 409, "Only active items can be revoked."));
  setup("/activity/access");
  await userEvent.click(await screen.findByRole("button", { name: "End all access" }));
  expect(await screen.findByText("Only active items can be revoked.")).toBeInTheDocument();
  expect(screen.getByRole("button", { name: "End it" })).toBeDisabled();
 });
 it("keeps the access you read in view when someone else signs in", async () => {
  const { cache } = setup("/activity/access");
  expect(await screen.findByRole("heading", { name: "Alice to Portal" })).toBeInTheDocument();
  vi.mocked(api.access).mockResolvedValue(listOf({ ...access, id: "access-2", userName: "Bob" }, access));
  await act(() => cache.invalidateQueries({ queryKey: ["activity"] }));
  expect(await screen.findByRole("button", { name: /Bob/ })).toHaveAttribute("aria-pressed", "false");
  expect(screen.getByRole("heading", { name: "Alice to Portal" })).toBeInTheDocument();
  await userEvent.click(screen.getByRole("button", { name: /Bob/ }));
  expect(await screen.findByRole("heading", { name: "Bob to Portal" })).toBeInTheDocument();
 });
 it("keeps the filters and the choice in the address", async () => {
  vi.mocked(api.access).mockResolvedValue({ ...listOf(), total: 21, page: 2 });
  const { testRouter: { history } } = setup("/activity/access?q=alice&show=approved&page=2&id=gone");
  const asked = (filters: object) => waitFor(() => expect(api.access).toHaveBeenLastCalledWith({ q: "alice", subject: "", show: "approved", page: 1, id: undefined, ...filters }, expect.any(AbortSignal)));
  await asked({ page: 2, id: "gone" });
  expect(await screen.findByText("There is no record of this access anymore.")).toBeInTheDocument();
  await userEvent.selectOptions(screen.getByLabelText("Who"), "Services");
  await asked({ subject: "client" });
  await userEvent.click(screen.getByRole("button", { name: "Next" }));
  await asked({ subject: "client", page: 3 });
  const search = screen.getByLabelText("Search access");
  await userEvent.clear(search);
  await userEvent.type(search, "bob");
  await asked({ q: "bob", subject: "client" });
  expect(history.location.search).toBe("?q=bob&subject=client&show=approved");
  act(() => history.back());
  await asked({ subject: "client" });
  expect(search).toHaveValue("alice");
 });
 it("confirms revocation and refreshes the list and dashboard cache", async () => {
  const { cache } = setup("/activity/records?kind=tokens");
  cache.setQueryData(["activity-overview"], overview);
  await userEvent.click(await screen.findByRole("button", { name: "Revoke" }));
  expect(api.revokeActivity).not.toHaveBeenCalled();
  expect(screen.getByRole("dialog", { name: "Confirm revocation" })).toBeInTheDocument();
  expect(await screen.findByText("Right now, that ends 1 access token.")).toBeInTheDocument();
  await userEvent.click(screen.getByRole("button", { name: "Cancel" }));
  expect(api.revokeActivity).not.toHaveBeenCalled();
  await userEvent.click(screen.getByRole("button", { name: "Revoke" }));
  vi.mocked(api.records).mockResolvedValue({ records: [{ ...record, status: "revoked", canRevoke: false }], total: 1, page: 1, pageSize: 10 });
  await userEvent.click(screen.getByRole("button", { name: "Confirm revoke" }));
  expect(await screen.findByText("Revocation completed.")).toBeInTheDocument();
  expect(api.revokeActivity).toHaveBeenCalledWith("tokens", record.id);
  expect(await screen.findByText("revoked", { selector: "span" })).toBeInTheDocument();
  expect(cache.getQueryState(["activity-overview"])?.isInvalidated).toBe(true);
 });
 it("offers the refresh token among the records too, before anything can be confirmed", async () => {
  let answer: (preview: RevocationPreview) => void = () => {};
  vi.mocked(api.previewRevocation).mockImplementation((kind, id) => kind === "tokens" ? new Promise(resolve => { answer = resolve; }) : Promise.resolve({ ends: [revocable("refresh", id)], appSessions: 0 }));
  setup("/activity/records?kind=tokens");
  await userEvent.click(await screen.findByRole("button", { name: "Revoke" }));
  expect(screen.getByRole("button", { name: "Confirm revoke" })).toBeDisabled();
  answer({ ends: [record], appSessions: 0, renewedBy: { ...record, kind: "refresh", id: "refresh-id" } });
  await userEvent.click(await screen.findByRole("button", { name: "Revoke the refresh token instead" }));
  expect(screen.getByText(/ends the app's offline access/)).toBeInTheDocument();
  expect(await screen.findByText("Right now, that ends 1 refresh token.")).toBeInTheDocument();
  await userEvent.click(screen.getByRole("button", { name: "Confirm revoke" }));
  expect(await screen.findByText("Revocation completed.")).toBeInTheDocument();
  expect(vi.mocked(api.revokeActivity).mock.calls).toEqual([["refresh", "refresh-id"]]);
 });
 it("shows a service with its API in one entry, and where to stop it", async () => {
  const token = revocable("tokens", "t9", { userId: undefined, subjectKind: "client", audience: "https://api.example.test", scopes: ["read"] });
  vi.mocked(api.access).mockResolvedValue(listOf({ id: "service-1", clientId: "sync", clientName: "Nightly Sync", audience: "https://api.example.test", active: true, lastAt: "2026-09-16T12:00:00Z", sessions: 0, refresh: [], tokens: 15, token }));
  setup("/activity/access");
  expect(await screen.findByRole("heading", { name: "Nightly Sync to https://api.example.test" })).toBeInTheDocument();
  expect(screen.getByRole("button", { name: /Nightly Sync\s*https:\/\/api.example.test\s*15 live tokens/ })).toBeInTheDocument();
  expect(facts()).toHaveLength(3); // nobody signs in, so there is nothing about that
  expect(facts()[1]).toMatch(/^Live tokens: 15, newest from .*For read\./);
  expect(screen.getByRole("link", { name: "View tokens" })).toHaveAttribute("href", `/activity/records?kind=tokens&status=active&q=sync&grantType=client_credentials&audience=${encodeURIComponent("https://api.example.test")}`);
  expect(screen.getByRole("link", { name: "Entries in the audit log" })).toHaveAttribute("href", "/audit?q=sync");
  await userEvent.click(screen.getByRole("button", { name: "End all access" }));
  expect(await screen.findByText(/Nightly Sync can get another one with its own credentials/)).toBeInTheDocument();
  expect(screen.getByRole("link", { name: "its permissions" })).toHaveAttribute("href", "/clients/sync?tab=permissions");
 });
 it("keeps a renewed refresh token on one row", async () => {
  vi.mocked(api.records).mockResolvedValue({ records: [{ ...record, kind: "refresh", renewed: 12, renewedAt: "2026-09-16T12:50:00Z" }], total: 1, page: 1, pageSize: 10 });
  setup("/activity/records?kind=refresh");
  expect(await screen.findByText(/^Renewed 12 times, last /)).toBeInTheDocument();
  expect(within(screen.getByLabelText("Status")).queryByRole("option", { name: "consumed" })).not.toBeInTheDocument();
 });
 it("says when, by whom and why a record ended", async () => {
  const gone = { ...record, status: "revoked", canRevoke: false, endedAt: "2026-09-16T12:20:00Z" };
  vi.mocked(api.records).mockResolvedValue({ records: [
   { ...gone, id: "1", reason: "revoked", endedBy: { kind: "user", id: "ines", name: "Ines" } },
   { ...gone, id: "2", reason: "client_revoked", endedBy: { kind: "client" } },
   { ...gone, id: "3", reason: "reuse", endedBy: { kind: "server" } },
   { ...gone, id: "4", reason: "sign_out", endedBy: { kind: "self" } },
   { ...gone, id: "5", endedAt: undefined }, // before this was stored
   { ...record, id: "6" },
  ], total: 6, page: 1, pageSize: 10 });
  setup("/activity/records");
  await screen.findByRole("link", { name: "Ines" });
  const cells = screen.getAllByRole("row").slice(1).map(row => within(row).getAllByRole("cell"));
  expect(cells.map(row => row[2].textContent)).toEqual(["revokedRevoked by Ines", "revokedThe app gave it back", "revokedA refresh token or code was used twice", "revokedSigned out", "revoked", "active"]);
  const end = `Ended: ${new Date(gone.endedAt).toLocaleString()}`, expiry = `Expires: ${new Date(record.expiresAt!).toLocaleString()}`;
  expect(cells.map(row => row[4].lastElementChild?.textContent)).toEqual([end, end, end, end, expiry, expiry]);
 });
 it("says how an approval and offline access ended", async () => {
  const at = "2026-09-16T15:00:00Z", by = { kind: "user", id: "ines", name: "Ines" } as const;
  vi.mocked(api.access).mockResolvedValue(listOf({ ...ended,
   approval: { ...ended.approval!, endedAt: at, endedBy: by, reason: "access_revoked" },
   endedRefresh: revocable("refresh", "f1", { status: "revoked", endedAt: at, endedBy: { kind: "server" }, reason: "reuse" }) }));
  setup("/activity/access?show=all");
  await screen.findByRole("heading", { name: "Alice to Portal" });
  const date = new Date(at).toLocaleString();
  expect(facts()[2]).toBe(`Offline access: None.The last refresh token ended on ${date}: A refresh token or code was used twice.`);
  expect(facts()[3]).toBe(`Approved: Access withdrawn by Ines on ${date}. They are asked again next time.`);
 });
 it("shows errors and allows retry without reporting a successful revocation", async () => {
  vi.mocked(api.revokeActivity).mockRejectedValue(new Error("Unable to revoke"));
  setup("/activity/records?kind=consents");
  await userEvent.click(await screen.findByRole("button", { name: "Revoke" }));
  expect(screen.getByText(/future sign-in requires consent again/)).toBeInTheDocument();
  await userEvent.click(screen.getByRole("button", { name: "Confirm revoke" }));
  expect(await screen.findByRole("alert")).toHaveTextContent("Unable to revoke");
  expect(screen.queryByText("Revocation completed.")).not.toBeInTheDocument();
 });
 it("disables confirmation and refreshes when a record expires before revocation", async () => {
  vi.mocked(api.revokeActivity).mockRejectedValue(new ApiError("ACTIVITY_NOT_ACTIVE", 409, "Only active items can be revoked."));
  setup("/activity/records?kind=tokens");
  await userEvent.click(await screen.findByRole("button", { name: "Revoke" }));
  vi.mocked(api.records).mockResolvedValue({ records: [{ ...record, status: "expired", canRevoke: false }], total: 1, page: 1, pageSize: 10 });
  await userEvent.click(screen.getByRole("button", { name: "Confirm revoke" }));
  expect(await screen.findByRole("alert")).toHaveTextContent("Only active items can be revoked.");
  expect(screen.getByRole("button", { name: "Confirm revoke" })).toBeDisabled();
  await waitFor(() => expect(screen.queryByRole("button", { name: "Revoke" })).not.toBeInTheDocument());
 });
 it.each(["consumed", "completed", "refused", "expired"])("does not offer revocation for %s records", async status => {
  vi.mocked(api.records).mockResolvedValue({ records: [{ ...record, status, canRevoke: false }], total: 1, page: 1, pageSize: 10 });
  setup("/activity/records?kind=tokens");
  await screen.findByRole("link", { name: "Portal" });
  expect(screen.queryByRole("button", { name: "Revoke" })).not.toBeInTheDocument();
 });
 it("shows empty and failed loading states", async () => {
  vi.mocked(api.records).mockResolvedValue({ records: [], total: 0, page: 1, pageSize: 10 });
  setup("/activity/records");
  expect(await screen.findByText("No records match.")).toBeInTheDocument();
  vi.mocked(api.records).mockRejectedValue(new Error("Activity unavailable"));
  await userEvent.selectOptions(screen.getByLabelText("Status"), "active");
  expect(await screen.findByRole("alert")).toHaveTextContent("Activity unavailable");
 });
 it("sends regular users from the dashboard to their profile without administrative requests", async () => {
  vi.mocked(api.session).mockResolvedValue({ user: { ...admin, role: "user" }, csrfToken: "csrf", expiresAt: new Date(Date.now() + 3600000).toISOString() });
  setup("/");
  expect(await screen.findByRole("heading", { name: "Change password" })).toBeInTheDocument();
  expect(api.activityOverview).not.toHaveBeenCalled();
 });
});
