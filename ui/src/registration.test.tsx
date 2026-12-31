import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { createMemoryHistory, createRouter, RouterProvider } from "@tanstack/react-router";
import { act, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { AuthProvider } from "./context/AuthContext";
import { ToastProvider } from "./context/ToastContext";
import { api, ApiError } from "./lib/api";
import { router } from "./router";
import type { InitialToken } from "./lib/registration";

vi.mock("./context/ConfigContext", () => ({ useConfig: () => ({ ui: { appName: "Test App", defaultTheme: "auto" }, version: "1", startedAtMs: 0 }) }));
vi.mock("./context/ThemeContext", () => ({ useTheme: () => ({ mode: "light", setMode: vi.fn() }) }));
const invitation: InitialToken = { id: "invitation-id", label: "Developer", issuedBy: "admin", issuedAt: "2026-01-01", expiresAt: "2099-01-01", maxUses: 1, uses: 0, status: "active", clients: [] };
const asked = () => vi.mocked(api.registrationTokens).mock.calls.map(([q, page]) => `${q} ${page}`);
function setup(path = "/clients/initial-access-tokens") {
 const cache = new QueryClient({ defaultOptions: { queries: { retry: false } } });
 const testRouter = createRouter({ routeTree: router.routeTree, history: createMemoryHistory({ initialEntries: [path] }) });
 render(<QueryClientProvider client={cache}><ToastProvider><AuthProvider><RouterProvider router={testRouter} /></AuthProvider></ToastProvider></QueryClientProvider>);
 return { cache, testRouter };
}
beforeEach(() => {
 Object.defineProperty(HTMLDialogElement.prototype, "showModal", { configurable: true, value: function(this: HTMLDialogElement) { this.setAttribute("open", ""); } });
 Object.defineProperty(HTMLDialogElement.prototype, "close", { configurable: true, value: function(this: HTMLDialogElement) { this.removeAttribute("open"); } });
 vi.spyOn(api, "session").mockResolvedValue({ user: { id: "admin", name: "Admin", email: "admin@example.com", role: "admin", active: true, createdAt: "2026-01-01", updatedAt: "2026-01-01" }, csrfToken: "csrf", expiresAt: "2099-01-01" });
 vi.spyOn(api, "registrationSettings").mockResolvedValue({ enabled: true, endpoint: "https://issuer.example/register" });
 vi.spyOn(api, "registrationTokens").mockResolvedValue({ tokens: [invitation], total: 1, page: 1, pageSize: 10 });
});
describe("dynamic registration administration", () => {
 it("searches while you type, keeps the search on the next page, and asks before it revokes", async () => {
  vi.mocked(api.registrationTokens).mockResolvedValue({ tokens: [invitation], total: 11, page: 1, pageSize: 10 });
  const revoke = vi.spyOn(api, "revokeRegistrationToken").mockResolvedValue(undefined);
  setup(); await screen.findByText("Developer");
  await userEvent.type(screen.getByLabelText("Search tokens"), "Dev");
  await waitFor(() => expect(asked()).toEqual([" 1", "Dev 1"]));
  await waitFor(() => expect(screen.getByRole("button", { name: "Next" })).toBeEnabled());
  await userEvent.click(screen.getByRole("button", { name: "Next" }));
  await waitFor(() => expect(asked()).toEqual([" 1", "Dev 1", "Dev 2"]));
  await userEvent.click(screen.getByRole("button", { name: "Revoke" })); expect(revoke).not.toHaveBeenCalled();
  await userEvent.click(within(screen.getByRole("dialog", { name: "Revoke Developer?" })).getByRole("button", { name: "Revoke token" }));
  await waitFor(() => expect(screen.queryByRole("dialog")).not.toBeInTheDocument());
  expect(revoke).toHaveBeenCalledWith(invitation.id);
  expect(asked()).toEqual([" 1", "Dev 1", "Dev 2", "Dev 2"]);
 });
 it("shows who issued each token and which clients came from it", async () => {
  const clients = [1, 2, 3, 4, 5, 6, 7].map((n) => ({ id: `app-${n}`, name: `App ${n}` }));
  vi.mocked(api.registrationTokens).mockResolvedValue({ tokens: [{ ...invitation, issuedByName: "Ines", maxUses: 10, uses: 9, clients }, { ...invitation, id: "old", status: "revoked" }], total: 2, page: 1, pageSize: 10 });
  setup();
  const [used, old] = within(await screen.findByRole("list", { name: "Initial access tokens" })).getAllByRole("listitem");
  expect(used).toHaveTextContent("9 of 10 registrations used: App 1, App 2, App 3, App 4, App 5 and 2 more (2 deleted since)");
  expect(within(used).getAllByRole("link", { name: "App 1" })[0]).toHaveAttribute("href", "/clients/app-1");
  expect(within(used).getByRole("link", { name: "Ines" })).toHaveAttribute("href", "/users/admin");
  await userEvent.click(within(used).getByText("Details"));
  expect(within(used).getByRole("link", { name: "App 7" })).toHaveAttribute("href", "/clients/app-7");
  expect(within(used).getByRole("link", { name: "Entries in the audit log" })).toHaveAttribute("href", "/audit?q=invitation-id");
  expect(old).toHaveTextContent(/0 of 1 registrations used.*by a deleted user/);
  expect(within(old).queryByRole("button", { name: "Revoke" })).not.toBeInTheDocument();
  await userEvent.click(within(used).getByRole("button", { name: "Revoke" }));
  expect(screen.getByRole("dialog", { name: "Revoke Developer?" })).toHaveTextContent("The clients that came from it stay.");
 });
 it("links a client that registered itself to its token", async () => {
  const client = { client_id: "notes", client_name: "Fieldnotes", client_id_issued_at: 1, updated_at: 1, has_client_secret: false, protocol_compatible: true, registration_origin: "dynamic", registration_initial_token_id: "invitation-id" };
  vi.spyOn(api, "clients").mockResolvedValue({ clients: [client], total: 1, page: 1, pageSize: 10 });
  vi.spyOn(api, "clientsInUse").mockResolvedValue({ clients: [] });
  vi.spyOn(api, "client").mockResolvedValue({ ...client, registration_initial_token_label: "Developer" });
  vi.spyOn(api, "openidMetadata").mockResolvedValue({});
  setup("/clients");
  expect(await screen.findByRole("link", { name: "Registered itself" })).toHaveAttribute("href", "/clients/initial-access-tokens?q=invitation-id");
  await userEvent.click(screen.getByRole("link", { name: "Fieldnotes" }));
  await userEvent.click(await screen.findByRole("link", { name: "Developer" }));
  expect(await screen.findByLabelText("Search tokens")).toHaveValue("invitation-id");
  expect(asked()).toEqual(["invitation-id 1"]);
 });
 it("shows newly issued tokens once without retaining them in the query cache", async () => {
  const issue = vi.spyOn(api, "issueRegistrationToken").mockResolvedValue({ credential: invitation, token: "iat_one-time-secret" });
  const { cache } = setup("/clients");
  await userEvent.type(await screen.findByLabelText("Search clients"), "Keep this search");
  const trigger = screen.getByRole("button", { name: "Issue initial access token" });
  await userEvent.click(trigger);
  expect(screen.getByRole("dialog", { name: "Issue an initial access token" })).toBeInTheDocument();
  await userEvent.type(await screen.findByLabelText("Label"), "Developer");
  await userEvent.click(screen.getByRole("button", { name: "Issue token" }));
  expect(await screen.findByText("iat_one-time-secret")).toBeInTheDocument();
  expect(issue).toHaveBeenCalledWith({ label: "Developer", maxUses: 1, lifetimeHours: 24 });
  expect(JSON.stringify(cache.getQueryCache().getAll().map(q => q.state.data))).not.toContain("iat_one-time-secret");
  await userEvent.click(screen.getByRole("button", { name: "Dismiss token" }));expect(screen.queryByText("iat_one-time-secret")).not.toBeInTheDocument();
  expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
  expect(trigger).toHaveFocus();
  expect(screen.getByLabelText("Search clients")).toHaveValue("Keep this search");
  await userEvent.click(trigger);
  expect(screen.queryByText("iat_one-time-secret")).not.toBeInTheDocument();
  expect(screen.getByLabelText("Label")).toHaveValue("");
 });
 it("keeps an in-flight issuance open and clears the token when Escape closes the dialog", async () => {
  let finish!: (value: { credential: InitialToken; token: string }) => void;
  vi.spyOn(api, "issueRegistrationToken").mockImplementation(() => new Promise(resolve => { finish = resolve; }));
  setup("/clients");
  await userEvent.click(await screen.findByRole("button", { name: "Issue initial access token" }));
  await userEvent.type(screen.getByLabelText("Label"), "Pending");
  await userEvent.click(screen.getByRole("button", { name: "Issue token" }));
  const dialog = screen.getByRole("dialog");
  fireEvent(dialog, new Event("cancel", { cancelable: true }));
  expect(dialog).toBeInTheDocument();
  expect(screen.getByRole("button", { name: "Cancel" })).toBeDisabled();
  await act(async () => { finish({ credential: invitation, token: "iat_pending_secret" }); });
  expect(await screen.findByText("iat_pending_secret")).toBeInTheDocument();
  fireEvent(dialog, new Event("cancel", { cancelable: true }));
  expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
  expect(screen.queryByText("iat_pending_secret")).not.toBeInTheDocument();
 });
 it.each([["/clients/registration", ""], ["/activity/initial-access-tokens?q=Dev&page=2", "?q=Dev&page=2"]])("leads from %s to the page of today", async (path, search) => {
  const { testRouter } = setup(path);
  await screen.findByRole("heading", { name: "Initial access tokens", level: 1 });
  expect(testRouter.history.location.href).toBe(`/clients/initial-access-tokens${search}`);
  expect(screen.getByRole("link", { name: "Clients" })).toHaveAttribute("aria-current", "page");
 });
 it("shows a new token in the list", async () => {
  vi.spyOn(api, "issueRegistrationToken").mockResolvedValue({ credential: invitation, token: "iat_once" });
  setup(); await screen.findByText("Developer");
  await userEvent.click(screen.getByRole("button", { name: "Issue initial access token" }));
  await userEvent.type(await screen.findByLabelText("Label"), "Another");
  await userEvent.click(screen.getByRole("button", { name: "Issue token" }));
  expect(await screen.findByText("iat_once")).toBeInTheDocument();
  await waitFor(() => expect(asked()).toEqual([" 1", " 1"]));
 });
 it("reports what goes wrong", async () => {
  vi.spyOn(api, "revokeRegistrationToken").mockRejectedValue(new ApiError("REGISTRATION_NOT_ACTIVE", 409, "This token is no longer active."));
  setup(); await userEvent.click(await screen.findByRole("button", { name: "Revoke" }));
  await userEvent.click(screen.getByRole("button", { name: "Revoke token" }));
  expect(await screen.findByRole("alert")).toHaveTextContent("This token is no longer active.");
  await userEvent.click(screen.getByRole("button", { name: "Cancel" }));
  vi.mocked(api.registrationTokens).mockRejectedValue(new ApiError("FAILED", 500, "Search unavailable"));
  await userEvent.type(screen.getByLabelText("Search tokens"), "x");
  expect(await screen.findByRole("alert")).toHaveTextContent("Search unavailable");
 });
 it("requires confirmation to replace client configuration access and clears the new credential on navigation", async () => {
  vi.spyOn(api, "client").mockResolvedValue({ client_id: "portal", client_name: "Portal", client_id_issued_at: 1, updated_at: 1, has_client_secret: false, protocol_compatible: true, registration_origin: "dynamic", registration_token_active: true, redirect_uris: ["https://rp.example/cb"] });
  const replace = vi.spyOn(api, "issueClientRegistrationToken").mockResolvedValue({ token: "rat_once" });
  const { cache } = setup("/clients/portal?tab=credentials");
  await userEvent.click(await screen.findByRole("button", { name: "Replace registration token" }));expect(replace).not.toHaveBeenCalled();
  await userEvent.click(screen.getByRole("button", { name: "Confirm issuance" }));expect(await screen.findByText("rat_once")).toBeInTheDocument();
  expect(JSON.stringify(cache.getQueryCache().getAll().map(q => q.state.data))).not.toContain("rat_once");
  await userEvent.click(screen.getByRole("link", { name: /Back to client search/ }));await screen.findByLabelText("Search clients");expect(screen.queryByText("rat_once")).not.toBeInTheDocument();
 });
});
