import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { createMemoryHistory, createRouter, RouterProvider } from "@tanstack/react-router";
import { act, render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { AuthProvider } from "./context/AuthContext";
import { ToastProvider } from "./context/ToastContext";
import { api, ApiError, type User } from "./lib/api";
import { type AccessStep, type ActivityOverview, type ActivityRecord, type RevocationPreview, type SignInAccess } from "./lib/activity";
import { activityPages } from "./lib/pages";
import { router } from "./router";

vi.mock("./context/ConfigContext", () => ({ useConfig: () => ({ ui: { appName: "Test App", defaultTheme: "auto" }, version: "1", startedAtMs: 0 }) }));
vi.mock("./context/ThemeContext", () => ({ useTheme: () => ({ mode: "light", setMode: vi.fn() }) }));
const admin: User = { id: "admin", name: "Admin", email: "admin@example.com", role: "admin", active: true, createdAt: "2026-01-01", updatedAt: "2026-01-01" };
const record: ActivityRecord = { id: "safe-record-id", kind: "tokens", status: "active", clientId: "portal", clientName: "Portal", userId: "alice", userEmail: "alice@example.com", scopes: ["openid", "profile"], createdAt: "2026-09-16T12:00:00Z", expiresAt: "2026-09-16T13:00:00Z", canRevoke: true };
const counts = { total: 12, active: 8, revoked: 2, expired: 1, completed: 1, refused: 0, consumed: 0 };
const overview: ActivityOverview = { generatedAt: "2026-09-16T12:00:00Z", protocolEnabled: true, users: 5, clients: 3, counts: { transactions: counts, codes: counts, tokens: counts, consents: counts, refresh: counts }, recent: [record] };
const step = (kind: AccessStep["kind"], id: string, more: Partial<AccessStep> = {}): AccessStep => ({ ...record, kind, id, canRevoke: false, ...more });
const signIn: SignInAccess = {
 id: "sign-in-1", clientId: "portal", clientName: "Portal", userId: "alice", userName: "Alice", startedAt: "2026-09-16T12:00:00Z",
 steps: [step("consents", "c1", { canRevoke: true, expiresAt: null }), step("session", "s1", { device: "Mozilla/5.0 (Windows NT 10.0; Win64; x64; rv:146.0) Gecko/20100101 Firefox/146.0" }), step("transactions", "r1", { status: "completed" }), step("id-token", "t1-id"), step("tokens", "t1", { canRevoke: true, audience: "userinfo" }), step("refresh", "f1", { canRevoke: true, renewed: 2 })],
};
function setup(path: string) {
 const cache = new QueryClient({ defaultOptions: { queries: { retry: false } } });
 const testRouter = createRouter({ routeTree: router.routeTree, history: createMemoryHistory({ initialEntries: [path] }) });
 render(<QueryClientProvider client={cache}><ToastProvider><AuthProvider><RouterProvider router={testRouter} /></AuthProvider></ToastProvider></QueryClientProvider>);
 return { cache, testRouter };
}
beforeEach(() => {
 vi.spyOn(api, "session").mockResolvedValue({ user: admin, csrfToken: "csrf", expiresAt: new Date(Date.now() + 3600000).toISOString() });
 vi.spyOn(api, "activity").mockImplementation(async (kind, params) => ({ records: [{ ...record, kind }], total: 11, page: params.page, pageSize: 10 }));
 vi.spyOn(api, "activityOverview").mockResolvedValue(overview);
 vi.spyOn(api, "revokeActivity").mockResolvedValue(undefined);
 vi.spyOn(api, "previewRevocation").mockImplementation(async (kind, id) => ({ ends: [{ ...record, kind, id }], appSessions: 0 }));
 vi.spyOn(api, "accessBySignIn").mockResolvedValue({ signIns: [signIn], total: 1, page: 1, pageSize: 10 });
 vi.spyOn(api, "clientsInUse").mockResolvedValue({ clients: [{ clientId: "portal", clientName: "Portal", tokens: 8, people: 2 }] });
 vi.spyOn(api, "signInHistory").mockResolvedValue({ from: "2026-09-15T13:00:00Z", succeeded: [...Array(23).fill(0), 1200], failed: [3, ...Array(23).fill(0)] });
});
describe("admin activity monitoring", () => {
 it.each(["/activity", "/activity/unknown", ...activityPages.map(page => page.to)])("keeps %s from regular users, asks the server nothing and hides the menu", async path => {
  const request = vi.spyOn(globalThis, "fetch");
  const sessions = vi.spyOn(api, "sessionActivity"), tokens = vi.spyOn(api, "registrationTokens");
  vi.mocked(api.session).mockResolvedValue({ user: { ...admin, role: "user" }, csrfToken: "csrf", expiresAt: new Date(Date.now() + 3600000).toISOString() });
  setup(path);
  expect(await screen.findByRole("heading", { name: "Access denied" })).toBeInTheDocument();
  for (const call of [request, sessions, tokens, api.activity, api.accessBySignIn, api.activityOverview]) expect(call).not.toHaveBeenCalled();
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
  expect(screen.getByRole("link", { name: /open sessions/ })).toHaveAttribute("href", "/activity/op-sessions?status=active");
  expect(await screen.findByRole("link", { name: /Alice Portal/ })).toHaveAttribute("href", "/activity/access?id=sign-in-1");
  expect(vi.mocked(api.accessBySignIn).mock.calls[0][0]).toEqual({ subject: "user" }); // no services
  expect(screen.getByText("Nothing right now.")).toBeInTheDocument();
  await userEvent.click(screen.getByRole("link", { name: /8 live access tokens/ }));
  expect(await screen.findByLabelText("Status")).toHaveValue("active");
  expect(api.activity).toHaveBeenCalledWith("tokens", { q: "", status: "active", grantType: "", audience: "", page: 1 }, expect.any(AbortSignal));
 });
 it("keeps the filters of a list in the address, so that Back and shared links show the same records", async () => {
  const { testRouter: { history } } = setup("/activity/tokens?q=42&grantType=client_credentials&page=2");
  const asked = (filters: object) => waitFor(() => expect(api.activity).toHaveBeenLastCalledWith("tokens", { q: "", status: "", grantType: "", audience: "", page: 1, ...filters }, expect.any(AbortSignal)));
  await asked({ q: "42", grantType: "client_credentials", page: 2 });
  const search = await screen.findByLabelText("Search activity");
  expect(search).toHaveValue("42");
  expect(screen.getByLabelText("Grant type")).toHaveValue("client_credentials");
  await userEvent.clear(search);
  await userEvent.type(search, "Alice");
  await userEvent.click(await screen.findByRole("button", { name: "Previous" })); // pages do not send the form
  await asked({ q: "42", grantType: "client_credentials" });
  expect(search).toHaveValue("Alice");
  await userEvent.type(search, "{Enter}");
  await asked({ q: "Alice", grantType: "client_credentials" });
  expect(history.location.search).toBe("?q=Alice&grantType=client_credentials");
  act(() => history.back());
  await waitFor(() => expect(search).toHaveValue("42"));
  await userEvent.click(screen.getByRole("link", { name: "Access tokens" }));
  await asked({});
  expect(search).toHaveValue("");
 });
 it("filters sessions by the address, and starts again from the menu", async () => {
  const sessions = vi.spyOn(api, "sessionActivity").mockResolvedValue({ records: [], total: 0, page: 1, pageSize: 10 });
  HTMLDialogElement.prototype.close = vi.fn(); // jsdom has none
  setup("/activity/logout-events?status=failed&q=42");
  await waitFor(() => expect(sessions).toHaveBeenLastCalledWith("logout-events", true, { q: "42", status: "failed", page: 1 }, expect.any(AbortSignal)));
  await userEvent.click(screen.getByRole("link", { name: "Logout events" }));
  await waitFor(() => expect(sessions).toHaveBeenLastCalledWith("logout-events", true, { q: "", status: "", page: 1 }, expect.any(AbortSignal)));
  expect(screen.getByLabelText("Search")).toHaveValue("");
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
   `/audit?action=token.reuse&from=${encodeURIComponent("2026-09-15T12:00:00.000Z")}`, "/activity/logout-events?status=failed",
  ]);
 });
 it("follows a sign-in and shows what a revocation ends before doing it", async () => {
  vi.mocked(api.previewRevocation).mockResolvedValue({ ends: [step("consents", "c1"), step("tokens", "t1"), step("refresh", "f1"), step("tokens", "another-sign-in")] as ActivityRecord[], appSessions: 1 });
  setup("/activity/access");
  expect(await screen.findByRole("heading", { name: "Alice to Portal" })).toBeInTheDocument();
  expect(screen.getAllByRole("heading", { level: 3 }).map(heading => heading.textContent)).toEqual(["Consent", "Provider session", "Sign-in request", "ID token", "Access token", "Refresh token"]);
  expect(screen.getByText(/Firefox on Windows/)).toBeInTheDocument();
  expect(screen.getByText(/Renewed 2 times/)).toBeInTheDocument();
  await userEvent.click(screen.getByRole("button", { name: "Revoke consent" }));
  expect(await screen.findByText("Ends 1 consent, 1 access token and 1 refresh token.")).toBeInTheDocument();
  expect(screen.getByText("Also ends 1 access token from other sign-ins to Portal.")).toBeInTheDocument();
  expect(screen.getByText(/Their session with Portal ends too/)).toBeInTheDocument();
  expect(screen.getAllByText("will end")).toHaveLength(3);
  await userEvent.click(screen.getByRole("button", { name: "Keep it" }));
  expect(screen.queryByText("will end")).not.toBeInTheDocument();
  expect(api.revokeActivity).not.toHaveBeenCalled();
  await userEvent.click(screen.getByRole("button", { name: "Revoke consent" }));
  await userEvent.click(await screen.findByRole("button", { name: "End all 4" }));
  expect(await screen.findByText("Access ended.")).toBeInTheDocument();
  expect(api.revokeActivity).toHaveBeenCalledWith("consents", "c1");
  expect(api.accessBySignIn).toHaveBeenCalledTimes(2);
 });
 it("warns that a refresh token replaces an ended access token, and offers to end it instead", async () => {
  const refresh = step("refresh", "f1") as ActivityRecord;
  vi.mocked(api.previewRevocation).mockImplementation(async kind => kind === "tokens"
   ? { ends: [step("tokens", "t1") as ActivityRecord], appSessions: 0, renewedBy: refresh }
   : { ends: [step("tokens", "t1") as ActivityRecord, refresh], appSessions: 0 });
  setup("/activity/access");
  await userEvent.click(await screen.findByRole("button", { name: "Revoke access token" }));
  expect(await screen.findByText("Portal still has a refresh token, so it can get a new access token at any time.")).toBeInTheDocument();
  expect(screen.queryByText(/The consent stays/)).not.toBeInTheDocument();
  await userEvent.click(screen.getByRole("button", { name: "End the refresh token instead" }));
  expect(await screen.findByText("Ends 1 access token and 1 refresh token.")).toBeInTheDocument();
  expect(screen.getByRole("button", { name: "Revoke refresh token" })).toHaveAttribute("aria-pressed", "true");
  expect(screen.getByRole("group", { name: "What this ends" })).toHaveFocus();
  expect(screen.getByText(/The consent stays/)).toBeInTheDocument();
  await userEvent.click(screen.getByRole("button", { name: "End all 2" }));
  expect(await screen.findByText("Access ended.")).toBeInTheDocument();
  expect(vi.mocked(api.revokeActivity).mock.calls).toEqual([["refresh", "f1"]]);
 });
 it("cannot end a step that has ended meanwhile", async () => {
  vi.mocked(api.previewRevocation).mockRejectedValue(new ApiError("ACTIVITY_NOT_ACTIVE", 409, "Only active items can be revoked."));
  setup("/activity/access");
  await userEvent.click(await screen.findByRole("button", { name: "Revoke access token" }));
  expect(await screen.findByRole("alert")).toHaveTextContent("Only active items can be revoked.");
  expect(screen.getByRole("button", { name: "End it" })).toBeDisabled();
 });
 it("filters only on submission and paginates with submitted values", async () => {
  setup("/activity/tokens");
  await screen.findByRole("link", { name: "Portal" });
  await userEvent.type(screen.getByLabelText("Search activity"), "Alice");
  await userEvent.selectOptions(screen.getByLabelText("Status"), "active");
  expect(api.activity).toHaveBeenCalledTimes(1);
  await userEvent.click(screen.getByRole("button", { name: "Search" }));
  await waitFor(() => expect(api.activity).toHaveBeenLastCalledWith("tokens", { q: "Alice", status: "active", grantType: "", audience: "", page: 1 }, expect.any(AbortSignal)));
  await userEvent.type(screen.getByLabelText("Search activity"), " unsubmitted");
  await userEvent.click(screen.getByRole("button", { name: "Next" }));
  await waitFor(() => expect(api.activity).toHaveBeenLastCalledWith("tokens", { q: "Alice", status: "active", grantType: "", audience: "", page: 2 }, expect.any(AbortSignal)));
  expect(await screen.findByText("11 records · Page 2 of 2 · 10 per page")).toBeInTheDocument();
 });
 it("confirms revocation and refreshes the list and dashboard cache", async () => {
  const { cache } = setup("/activity/tokens");
  cache.setQueryData(["activity-overview"], overview);
  await userEvent.click(await screen.findByRole("button", { name: "Revoke" }));
  expect(api.revokeActivity).not.toHaveBeenCalled();
  expect(screen.getByRole("dialog", { name: "Confirm revocation" })).toBeInTheDocument();
  expect(await screen.findByText("Right now, that ends 1 access token.")).toBeInTheDocument();
  await userEvent.click(screen.getByRole("button", { name: "Cancel" }));
  expect(api.revokeActivity).not.toHaveBeenCalled();
  await userEvent.click(screen.getByRole("button", { name: "Revoke" }));
  vi.mocked(api.activity).mockResolvedValue({ records: [{ ...record, status: "revoked", canRevoke: false }], total: 1, page: 1, pageSize: 10 });
  await userEvent.click(screen.getByRole("button", { name: "Confirm revoke" }));
  expect(await screen.findByText("Revocation completed.")).toBeInTheDocument();
  expect(api.revokeActivity).toHaveBeenCalledWith("tokens", record.id);
  expect(await screen.findByText("revoked", { selector: "span" })).toBeInTheDocument();
  expect(cache.getQueryState(["activity-overview"])?.isInvalidated).toBe(true);
 });
 it("offers the refresh token on the access tokens page too, before anything can be confirmed", async () => {
  let answer: (preview: RevocationPreview) => void = () => {};
  vi.mocked(api.previewRevocation).mockImplementation((kind, id) => kind === "tokens" ? new Promise(resolve => { answer = resolve; }) : Promise.resolve({ ends: [{ ...record, kind, id }], appSessions: 0 }));
  setup("/activity/tokens");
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
  const service: SignInAccess = { id: "service-1", clientId: "sync", clientName: "Nightly Sync", audience: "https://api.example.test", startedAt: "2026-09-16T12:00:00Z", steps: [step("tokens", "t9", { canRevoke: true, userId: undefined, subjectKind: "client", audience: "https://api.example.test", live: 15 })] };
  vi.mocked(api.accessBySignIn).mockResolvedValue({ signIns: [service], total: 1, page: 1, pageSize: 10 });
  setup("/activity/access");
  expect(await screen.findByRole("heading", { name: "Nightly Sync to https://api.example.test" })).toBeInTheDocument();
  expect(screen.getByRole("button", { name: /Nightly Sync\s*https:\/\/api.example.test/ })).toBeInTheDocument();
  expect(screen.getByText(/The newest of 15 live tokens/)).toBeInTheDocument();
  await userEvent.click(screen.getByRole("button", { name: "Revoke access token" }));
  expect(await screen.findByText(/Nightly Sync can get another one with its own credentials/)).toBeInTheDocument();
  expect(screen.getByRole("link", { name: "its permissions" })).toHaveAttribute("href", "/clients/sync?tab=permissions");
 });
 it("keeps a renewed refresh token on one row", async () => {
  vi.mocked(api.activity).mockResolvedValue({ records: [{ ...record, kind: "refresh", renewed: 12, renewedAt: "2026-09-16T12:50:00Z" }], total: 1, page: 1, pageSize: 10 });
  setup("/activity/refresh");
  expect(await screen.findByText(/^Renewed 12 times, last /)).toBeInTheDocument();
  expect(within(screen.getByLabelText("Status")).queryByRole("option", { name: "consumed" })).not.toBeInTheDocument();
 });
 it("filters sign-in requests by the ones people refused", async () => {
  setup("/activity/transactions");
  await userEvent.selectOptions(await screen.findByLabelText("Status"), "refused");
  await userEvent.click(screen.getByRole("button", { name: "Search" }));
  await waitFor(() => expect(api.activity).toHaveBeenLastCalledWith("transactions", { q: "", status: "refused", grantType: "", audience: "", page: 1 }, expect.any(AbortSignal)));
 });
 it("shows errors and allows retry without reporting a successful revocation", async () => {
  vi.mocked(api.revokeActivity).mockRejectedValue(new Error("Unable to revoke"));
  setup("/activity/consents");
  await userEvent.click(await screen.findByRole("button", { name: "Revoke" }));
  expect(screen.getByText(/future sign-in requires consent again/)).toBeInTheDocument();
  await userEvent.click(screen.getByRole("button", { name: "Confirm revoke" }));
  expect(await screen.findByRole("alert")).toHaveTextContent("Unable to revoke");
  expect(screen.queryByText("Revocation completed.")).not.toBeInTheDocument();
 });
 it("disables confirmation and refreshes when a record expires before revocation", async () => {
  vi.mocked(api.revokeActivity).mockRejectedValue(new ApiError("ACTIVITY_NOT_ACTIVE", 409, "Only active items can be revoked."));
  setup("/activity/tokens");
  await userEvent.click(await screen.findByRole("button", { name: "Revoke" }));
  vi.mocked(api.activity).mockResolvedValue({ records: [{ ...record, status: "expired", canRevoke: false }], total: 1, page: 1, pageSize: 10 });
  await userEvent.click(screen.getByRole("button", { name: "Confirm revoke" }));
  expect(await screen.findByRole("alert")).toHaveTextContent("Only active items can be revoked.");
  expect(screen.getByRole("button", { name: "Confirm revoke" })).toBeDisabled();
  await waitFor(() => expect(screen.queryByRole("button", { name: "Revoke" })).not.toBeInTheDocument());
 });
 it.each(["consumed", "completed", "refused", "expired"])("does not offer revocation for %s records", async status => {
  vi.mocked(api.activity).mockResolvedValue({ records: [{ ...record, status, canRevoke: false }], total: 1, page: 1, pageSize: 10 });
  setup("/activity/tokens");
  await screen.findByRole("link", { name: "Portal" });
  expect(screen.queryByRole("button", { name: "Revoke" })).not.toBeInTheDocument();
 });
 it("shows empty and failed loading states", async () => {
  vi.mocked(api.activity).mockResolvedValue({ records: [], total: 0, page: 1, pageSize: 10 });
  setup("/activity/codes");
  expect(await screen.findByText("No activity records match.")).toBeInTheDocument();
  vi.mocked(api.activity).mockRejectedValue(new Error("Activity unavailable"));
  await userEvent.click(screen.getByRole("button", { name: "Refresh" }));
  expect(await screen.findByRole("alert")).toHaveTextContent("Activity unavailable");
 });
 it("sends regular users from the dashboard to their profile without administrative requests", async () => {
  vi.mocked(api.session).mockResolvedValue({ user: { ...admin, role: "user" }, csrfToken: "csrf", expiresAt: new Date(Date.now() + 3600000).toISOString() });
  setup("/");
  expect(await screen.findByRole("heading", { name: "Change password" })).toBeInTheDocument();
  expect(api.activityOverview).not.toHaveBeenCalled();
 });
});
