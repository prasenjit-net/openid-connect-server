import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { createMemoryHistory, createRouter, RouterProvider } from "@tanstack/react-router";
import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, expect, it, vi } from "vitest";
import { AuthProvider } from "./context/AuthContext";
import { ToastProvider } from "./context/ToastContext";
import { api, ApiError } from "./lib/api";
import type { SignInRequest } from "./lib/signInRequests";
import { router } from "./router";

vi.mock("./context/ConfigContext", () => ({ useConfig: () => ({ ui: { appName: "Test App", defaultTheme: "auto" }, version: "1", startedAtMs: 0 }) }));
vi.mock("./context/ThemeContext", () => ({ useTheme: () => ({ mode: "light", setMode: vi.fn() }) }));

const inMinutes = (minutes: number) => new Date(Date.now() + minutes * 60_000 - 1000).toISOString();
const waiting: SignInRequest = { id: "request", status: "signing_in", clientId: "ledgerline", clientName: "Ledgerline", startedAt: "2026-01-01T08:00:00Z", waitsUntil: inMinutes(7), scopes: ["openid", "profile", "email"], redirectUri: "https://ledgerline.example.test/callback" };
const amara = { userId: "amara", userName: "Amara Okafor", userEmail: "amara@example.test", sessionId: "browser" };
const ended = (more: Partial<SignInRequest>): SignInRequest => ({ ...waiting, ...amara, waitsUntil: undefined, ...more });

const show = (...requests: SignInRequest[]) => vi.mocked(api.signInRequests).mockResolvedValue({ requests: requests.map((request, index) => ({ ...request, id: `${request.id}-${index}` })), total: requests.length, page: 1, pageSize: 10, keptSeconds: 600 });
beforeEach(() => {
  HTMLDialogElement.prototype.showModal = function () { this.setAttribute("open", ""); };
  vi.spyOn(api, "signInRequests"); show(waiting);
  vi.spyOn(api, "revokeActivity").mockResolvedValue(undefined);
});
function setup(path = "/activity/sign-in-requests") {
  const admin = { id: "admin", name: "Admin", email: "admin@example.test", role: "admin" as const, active: true, createdAt: "2026-01-01", updatedAt: "2026-01-01" };
  vi.spyOn(api, "session").mockResolvedValue({ user: admin, csrfToken: "csrf", expiresAt: new Date(Date.now() + 3600000).toISOString() });
  const testRouter = createRouter({ routeTree: router.routeTree, history: createMemoryHistory({ initialEntries: [path] }) });
  render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } })}><ToastProvider><AuthProvider><RouterProvider router={testRouter} /></AuthProvider></ToastProvider></QueryClientProvider>);
  return testRouter;
}
const items = async () => within(await screen.findByRole("list", { name: "Sign-in requests" })).getAllByRole("listitem");
/** Each request without its details: who and where to, how it stands, and what that means. */
const summaries = async () => (await items()).map((item) => [within(item).getByRole("heading").textContent, item.querySelector("h2 + p")?.textContent]);

it("says what each request waits for, or how it ended", async () => {
  show(
    { ...waiting, loginHint: "tomas@example.test" },
    { ...waiting, ...amara, status: "approving" },
    { ...waiting, ...amara, status: "collecting", codeId: "code", waitsUntil: inMinutes(1) },
    ended({ status: "signed_in", declined: ["email"], accessId: "access" }),
    ended({ status: "signed_in", prompt: ["none"], accessId: "access" }),
    ended({ status: "refused" }),
    ended({ status: "uncollected" }),
    ended({ status: "cancelled" }),
    ended({ status: "expired", userId: undefined, userName: undefined, userEmail: undefined }),
  );
  setup();
  expect(await summaries()).toEqual([
    ["Someone to Ledgerlinewaiting for sign-in", "Nobody has signed in yet. Ledgerline expects tomas@example.test."],
    ["Amara Okafor to Ledgerlinewaiting for approval", "They have not answered yet whether Ledgerline may have openid, profile and email."],
    ["Amara Okafor to Ledgerlinewaiting for the app", "Ledgerline got the answer, but not its tokens yet."],
    ["Amara Okafor to Ledgerlinesigned in", "Ledgerline got openid and profile. They declined email."],
    ["Amara Okafor to Ledgerlinesigned in", "Ledgerline got openid, profile and email, without asking them."],
    ["Amara Okafor to Ledgerlinerefused", "They did not allow Ledgerline to sign them in."],
    ["Amara Okafor to Ledgerlinenot used by the app", "Ledgerline got the answer, but never exchanged it for tokens. Check what it does at its redirect address."],
    ["Amara Okafor to Ledgerlinecancelled", "An administrator cancelled it, or their session ended."],
    ["Someone to Ledgerlinetimed out", "Nobody finished it in time."],
  ]);
  expect(screen.getByText(/removed about 10 minutes after it began/)).toBeInTheDocument();
  expect(screen.getByRole("link", { name: "approvals" })).toHaveAttribute("href", "/audit?action=consent.grant");
  expect(screen.getByRole("link", { name: "refusals" })).toHaveAttribute("href", "/audit?action=consent.refuse");
  const list = await items();
  expect(list.map((item) => /\d+ min left/.exec(item.textContent ?? "")?.[0])).toEqual(["7 min left", "7 min left", "1 min left", ...Array(6).fill(undefined)]);
  expect(list.map((item) => within(item).queryAllByRole("button").length)).toEqual([1, 1, 1, 0, 0, 0, 0, 0, 0]); // only what waits can be cancelled
  expect(within(list[3]).getByRole("link", { name: "View access" })).toHaveAttribute("href", "/activity/access?id=access&show=all");
  expect(within(list[3]).getByRole("link", { name: "View session" })).toHaveAttribute("href", "/activity/sessions?q=browser");
  expect(within(list[0]).queryByRole("link", { name: /^View/ })).not.toBeInTheDocument();
});

it("says who or what cancelled a request", async () => {
  show(
    ended({ status: "cancelled", reason: "revoked", endedBy: { kind: "user", id: "ines", name: "Ines" } }),
    ended({ status: "cancelled", reason: "revoked", endedBy: { kind: "user" } }),
    ended({ status: "cancelled", reason: "sign_out", endedBy: { kind: "self" } }),
    ended({ status: "cancelled", reason: "access_revoked", endedBy: { kind: "user", id: "ines", name: "Ines" } }),
  );
  setup();
  expect((await summaries()).map(([, outcome]) => outcome)).toEqual([
    "Ines cancelled it.",
    "An administrator cancelled it.",
    "Their session ended before they finished.",
    "The access of Ledgerline was withdrawn before they finished.",
  ]);
});

it("shows what the app asked for in the details", async () => {
  show(ended({ status: "signed_in", approvedAt: "2026-01-01T08:00:35Z", prompt: ["login", "consent"], maxAge: 300 }));
  setup();
  const details = Array.from((await items())[0].querySelectorAll("dl > div"), (row) => [row.children[0].textContent, row.children[1].textContent]);
  expect(details).toEqual([
    ["Asked for", "openid, profile, email"],
    ["Demanded", "a new sign-in, a sign-in at most 300 seconds old, approval again"],
    ["Answered", new Date("2026-01-01T08:00:35Z").toLocaleString()],
    ["Returns to", "https://ledgerline.example.test/callback"],
    ["Records", "The request and what it led to"],
  ]);
  expect(screen.getByRole("link", { name: "The request and what it led to" })).toHaveAttribute("href", "/activity/records?q=request-0");
});

it("asks before it cancels a request, and cancels the code once there is one", async () => {
  show(waiting, { ...waiting, ...amara, status: "collecting", codeId: "code" });
  setup();
  const cancel = async (index: number) => userEvent.click(within((await items())[index]).getByRole("button", { name: "Cancel" }));
  await cancel(0);
  const dialog = within(screen.getByRole("dialog", { name: "Cancel this request?" }));
  expect(dialog.getByText("Ledgerline cannot finish this sign-in anymore. The person can start again from the app.")).toBeInTheDocument();
  await userEvent.click(dialog.getByRole("button", { name: "Keep it" }));
  expect(api.revokeActivity).not.toHaveBeenCalled();
  expect(screen.queryByRole("dialog")).not.toBeInTheDocument();

  const loads = vi.mocked(api.signInRequests).mock.calls.length;
  await cancel(0);
  await userEvent.click(screen.getByRole("button", { name: "Cancel request" }));
  expect(await screen.findByText("Request cancelled.")).toBeInTheDocument();
  await waitFor(() => expect(vi.mocked(api.signInRequests).mock.calls.length).toBeGreaterThan(loads));
  await cancel(1);
  await userEvent.click(screen.getByRole("button", { name: "Cancel request" }));
  await waitFor(() => expect(vi.mocked(api.revokeActivity).mock.calls).toEqual([["transactions", "request-0"], ["codes", "code"]]));
});

it("does not say that it cancelled a request that has moved on", async () => {
  vi.mocked(api.revokeActivity).mockRejectedValue(new ApiError("ACTIVITY_NOT_ACTIVE", 409, "Only active items can be revoked."));
  setup();
  await userEvent.click(await screen.findByRole("button", { name: "Cancel" }));
  await userEvent.click(screen.getByRole("button", { name: "Cancel request" }));
  expect(await screen.findByRole("alert")).toHaveTextContent("It has moved on in the meantime");
  expect(screen.queryByRole("button", { name: "Cancel request" })).not.toBeInTheDocument();
  expect(screen.queryByText("Request cancelled.")).not.toBeInTheDocument();
});

it("keeps the search and the filter in the address", async () => {
  const testRouter = setup("/activity/sign-in-requests?q=ledger&page=3");
  await items();
  expect(api.signInRequests).toHaveBeenLastCalledWith({ q: "ledger", status: "", page: 3 }, expect.anything());
  await userEvent.selectOptions(screen.getByRole("combobox", { name: "State" }), "Not finished");
  await waitFor(() => expect(api.signInRequests).toHaveBeenLastCalledWith({ q: "ledger", status: "unfinished", page: 1 }, expect.anything()));
  expect(testRouter.history.location.href).toBe("/activity/sign-in-requests?q=ledger&status=unfinished");
  show();
  await userEvent.type(screen.getByRole("searchbox", { name: "Search sign-in requests" }), "x");
  expect(await screen.findByText("Nothing matches.")).toBeInTheDocument();
});
