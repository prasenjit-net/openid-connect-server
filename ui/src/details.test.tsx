import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { createMemoryHistory, createRouter, RouterProvider } from "@tanstack/react-router";
import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { AuthProvider } from "./context/AuthContext";
import { ToastProvider } from "./context/ToastContext";
import type { Access, ActivityRecord } from "./lib/activity";
import { api, ApiError, type User } from "./lib/api";
import type { OIDCClient } from "./lib/clients";
import type { SessionApp, SessionRecord } from "./lib/sessions";
import { router } from "./router";

vi.mock("./context/ConfigContext", () => ({ useConfig: () => ({ ui: { appName: "Test App", defaultTheme: "auto" }, version: "1", startedAtMs: 0 }) }));
vi.mock("./context/ThemeContext", () => ({ useTheme: () => ({ mode: "light", setMode: vi.fn() }) }));

const admin: User = { id: "admin", name: "Admin", email: "admin@example.com", role: "admin", active: true, createdAt: "2026-01-01", updatedAt: "2026-01-01" };
const alice: User = { ...admin, id: "alice-id", name: "Alice", email: "alice@example.com", role: "user" };
const client: OIDCClient = { client_id: "portal-id", client_name: "Portal", client_id_issued_at: 1234567890, updated_at: 1234567890, has_client_secret: true, client_secret_expires_at: 0, redirect_uris: ["https://app.example.com/cb"], application_type: "web", token_endpoint_auth_method: "client_secret_basic", response_types: ["code"], grant_types: ["authorization_code"], protocol_compatible: true };
const refresh: ActivityRecord = { id: "f1", kind: "refresh", status: "active", clientId: "portal-id", clientName: "Portal", scopes: ["openid"], createdAt: null, expiresAt: null, canRevoke: true };
const access: Access = { id: "access-1", clientId: "portal-id", clientName: "Portal", userId: "alice-id", userName: "Alice", userEmail: "alice@example.com", active: true, lastAt: "2026-01-01T12:00:00Z", sessions: 1, refresh: [refresh], tokens: 1 };
const app: SessionApp = { id: "app-1", clientId: "portal-id", clientName: "Portal", status: "active", createdAt: "2026-01-01T12:00:00Z", notices: [] };
const session: SessionRecord = { id: "session-1", userId: "alice-id", userName: "Alice", status: "active", current: false, device: "Mozilla/5.0 (Windows NT 10.0; Win64; x64; rv:146.0) Gecko/20100101 Firefox/146.0", createdAt: "2026-01-01T12:00:00Z", lastSeenAt: "2026-01-01T12:00:00Z", expiresAt: "2026-01-01T20:00:00Z", endedAt: "0001-01-01", apps: [app, { ...app, id: "app-2", clientName: "Wiki" }, { ...app, id: "app-3", clientName: "Left", status: "ended" }] };
const listOf = (access: Access[], total = access.length) => ({ access, total, page: 1, pageSize: 10, refreshEnabled: true });
const sessionsOf = (records: SessionRecord[]) => ({ records, total: records.length, page: 1, pageSize: 10 });

function setup(path: string) {
  const testRouter = createRouter({ routeTree: router.routeTree, history: createMemoryHistory({ initialEntries: [path] }) });
  render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}><ToastProvider><AuthProvider><RouterProvider router={testRouter} /></AuthProvider></ToastProvider></QueryClientProvider>);
  return testRouter;
}
const region = async (name: string) => within(await screen.findByRole("region", { name }));

beforeEach(() => {
  HTMLDialogElement.prototype.showModal = function () { this.setAttribute("open", ""); };
  vi.spyOn(api, "session").mockResolvedValue({ user: admin, csrfToken: "csrf", expiresAt: new Date(Date.now() + 3_600_000).toISOString() });
  vi.spyOn(api, "user").mockResolvedValue(alice);
  vi.spyOn(api, "client").mockResolvedValue(client);
  vi.spyOn(api, "access").mockResolvedValue(listOf([access]));
  vi.spyOn(api, "sessions").mockResolvedValue(sessionsOf([session]));
});

describe("the page of a person", () => {
  it("shows which apps they can use and where they are signed in, each with its details", async () => {
    setup("/users/alice-id");
    const apps = await region("Has access to");
    expect(await apps.findByRole("link", { name: /^Portal\s*signed in and offline access/ })).toHaveAttribute("href", "/activity/access?q=alice-id&id=access-1");
    expect(apps.getByRole("link", { name: "Access that has ended" })).toHaveAttribute("href", "/activity/access?q=alice-id&show=all");
    expect(api.access).toHaveBeenCalledWith({ q: "alice-id" }, expect.any(AbortSignal));
    const browsers = await region("Signed in with");
    expect(await browsers.findByRole("link", { name: /^Firefox on Windows/ })).toHaveAttribute("href", "/activity/sessions?q=session-1");
    expect(browsers.getByText("Portal, Wiki")).toBeInTheDocument(); // without the app that they left
    expect(browsers.getByRole("link", { name: "Sessions that have ended" })).toHaveAttribute("href", "/activity/sessions?q=alice-id");
    expect(api.sessions).toHaveBeenCalledWith(true, { q: "alice-id", status: "active" }, expect.any(AbortSignal));
    expect(screen.getByRole("link", { name: "View audit log" })).toHaveAttribute("href", "/audit?q=alice-id");
  });
  it("signs them out everywhere, and shows that", async () => {
    const end = vi.spyOn(api, "endUserSessions").mockResolvedValue({ localOutcome: "ended", deliveryStatus: "pending_or_unconfirmed" });
    setup("/users/alice-id");
    const browsers = await region("Signed in with");
    await userEvent.click(await browsers.findByRole("button", { name: "Sign out everywhere" }));
    const dialog = within(screen.getByRole("dialog", { name: "Sign out Alice everywhere?" }));
    await userEvent.click(dialog.getByRole("checkbox", { name: "Also end the offline access of all their apps" }));
    await userEvent.type(dialog.getByLabelText("Confirm your password"), "secret");
    vi.mocked(api.access).mockResolvedValue(listOf([]));
    vi.mocked(api.sessions).mockResolvedValue(sessionsOf([]));
    await userEvent.click(dialog.getByRole("button", { name: "Sign out everywhere" }));
    expect(await browsers.findByText("Not signed in.")).toBeInTheDocument();
    expect(await (await region("Has access to")).findByText("No app has access for them now.")).toBeInTheDocument();
    expect(end).toHaveBeenCalledWith("alice-id", "secret", true);
    expect(browsers.queryByRole("button", { name: "Sign out everywhere" })).not.toBeInTheDocument();
  });
  it("shows at once what a change of the account has ended", async () => {
    vi.spyOn(api, "updateUser").mockResolvedValue({ ...alice, active: false });
    setup("/users/alice-id");
    expect(await (await region("Signed in with")).findByText("Firefox on Windows")).toBeInTheDocument();
    vi.mocked(api.sessions).mockResolvedValue(sessionsOf([]));
    await userEvent.click(screen.getByRole("button", { name: "Save changes" }));
    expect(await screen.findByText("Not signed in.")).toBeInTheDocument();
  });
  it("keeps the rest of the page when access cannot be loaded", async () => {
    vi.mocked(api.access).mockRejectedValue(new ApiError("INTERNAL_ERROR", 500, "Please try again."));
    setup("/users/alice-id");
    expect(await (await region("Has access to")).findByRole("alert")).toHaveTextContent("Please try again.");
    expect(screen.getByRole("heading", { name: "Edit user" })).toBeInTheDocument();
  });
});

describe("the page of an app", () => {
  it("shows who has access through it, people and services", async () => {
    vi.mocked(api.access).mockResolvedValue(listOf([access, { id: "access-2", clientId: "portal-id", clientName: "Portal", audience: "https://api.example.test", active: true, lastAt: null, sessions: 0, refresh: [], tokens: 3 }], 12));
    setup("/clients/portal-id");
    expect(await screen.findByRole("link", { name: "connect" })).toHaveAttribute("aria-current", "page");
    expect(api.access).not.toHaveBeenCalled(); // before someone looks
    await userEvent.click(screen.getByRole("link", { name: "access" }));
    const people = await region("Who has access");
    expect(await people.findByRole("link", { name: /^Alice\s*signed in and offline access/ })).toHaveAttribute("href", "/activity/access?q=portal-id&id=access-1");
    expect(people.getByRole("link", { name: /^https:\/\/api\.example\.test\s*3 live tokens/ })).toBeInTheDocument();
    expect(people.getByRole("link", { name: "All 12, and access that has ended" })).toHaveAttribute("href", "/activity/access?q=portal-id&show=all");
    await waitFor(() => expect(api.access).toHaveBeenCalledWith({ q: "portal-id" }, expect.any(AbortSignal)));
  });
  it("says so when nobody has access", async () => {
    vi.mocked(api.access).mockResolvedValue(listOf([]));
    setup("/clients/portal-id?tab=access");
    expect(await screen.findByText("Nobody has access through this app now.")).toBeInTheDocument();
  });
});
