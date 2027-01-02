import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { createMemoryHistory, createRouter, RouterProvider } from "@tanstack/react-router";
import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { AuthProvider } from "./context/AuthContext";
import { ToastProvider } from "./context/ToastContext";
import { api, ApiError } from "./lib/api";
import type { ResourceDetail } from "./lib/oauth";
import { router } from "./router";

vi.mock("./context/ConfigContext", () => ({ useConfig: () => ({ ui: { appName: "Test App", defaultTheme: "auto" }, version: "1", startedAtMs: 0 }) }));
vi.mock("./context/ThemeContext", () => ({ useTheme: () => ({ mode: "light", setMode: vi.fn() }) }));
const orders: ResourceDetail = {
  id: "orders", audience: "https://orders.example", scopes: ["read", "write"], enabled: true, managed: false, clientCount: 2, userCount: 1,
  clients: [{ id: "shop", name: "Shop", scopes: ["read", "write"], introspects: false }, { id: "report", name: "Reports", scopes: ["read"], introspects: true }],
  users: [{ id: "ada", name: "Ada", email: "ada@example.com", scopes: ["write"] }],
};
const entry = (audience: string) => screen.getByText(audience).closest("li")!;
async function setup() {
  const testRouter = createRouter({ routeTree: router.routeTree, history: createMemoryHistory({ initialEntries: ["/resources"] }) });
  const cache = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  cache.setQueryData(["oauth-policy", "shop"], { stale: true });
  render(<QueryClientProvider client={cache}><ToastProvider><AuthProvider><RouterProvider router={testRouter} /></AuthProvider></ToastProvider></QueryClientProvider>);
  await screen.findByText(orders.audience);
  return cache;
}
beforeEach(() => {
  Object.defineProperty(HTMLDialogElement.prototype, "showModal", { configurable: true, value: function(this: HTMLDialogElement) { this.setAttribute("open", ""); } });
  vi.spyOn(api, "session").mockResolvedValue({ user: { id: "admin", name: "Admin", email: "admin@example.com", role: "admin", active: true, createdAt: "2026-01-01", updatedAt: "2026-01-01" }, csrfToken: "csrf", expiresAt: "2099-01-01" });
  vi.spyOn(api, "resources").mockResolvedValue({ resources: [
    orders,
    { ...orders, id: "file", audience: "https://file.example", managed: true, clientCount: 0, userCount: 0 },
    { ...orders, id: "off", audience: "https://off.example", enabled: false },
    { ...orders, id: "double", audience: "https://double.example", overridden: true },
  ] });
  vi.spyOn(api, "resource").mockResolvedValue(orders);
  vi.spyOn(api, "updateResource").mockResolvedValue(orders);
  vi.spyOn(api, "deleteResource").mockResolvedValue(undefined);
});

describe("API resources", () => {
  it("shows each resource, and offers no changes to those from the configuration file", async () => {
    await setup();
    expect(screen.getByRole("heading", { name: "API resources", level: 1 })).toBeInTheDocument();
    expect(entry(orders.audience)).toHaveTextContent(/Enabled.*Scopes: read, write.*Used by 2 clients and 1 user/);
    expect(entry("https://file.example")).toHaveTextContent("Managed in configuration");
    expect(within(entry("https://file.example")).queryByRole("button")).not.toBeInTheDocument();
    expect(within(entry("https://double.example")).getAllByRole("button").map((button) => button.textContent)).toEqual(["Delete"]);
    await userEvent.click(within(entry("https://off.example")).getByRole("button", { name: "Enable" }));
    expect(api.updateResource).toHaveBeenCalledWith("off", { enabled: true });
  });

  it("adds a resource and keeps the form when that fails", async () => {
    const create = vi.spyOn(api, "createResource").mockRejectedValueOnce(new ApiError("CONFLICT", 409, "Already exists.")).mockResolvedValue(orders);
    await setup();
    await userEvent.click(screen.getByRole("button", { name: "Add API resource" }));
    const dialog = within(screen.getByRole("dialog", { name: "Add an API resource" }));
    await userEvent.type(dialog.getByLabelText(/Audience/), "https://new.example");
    await userEvent.type(dialog.getByLabelText("Scopes"), "read");
    await userEvent.click(dialog.getByRole("button", { name: "Add scope" }));
    await userEvent.type(dialog.getByLabelText("Scopes 2"), "write");
    await userEvent.click(dialog.getByRole("button", { name: "Add API resource" }));
    expect(await dialog.findByRole("alert")).toHaveTextContent("Already exists.");
    await userEvent.click(dialog.getByRole("button", { name: "Add API resource" }));
    await waitFor(() => expect(screen.queryByRole("dialog")).not.toBeInTheDocument());
    expect(create).toHaveBeenLastCalledWith({ audience: "https://new.example", scopes: ["read", "write"] });
  });

  it("saves added scopes at once, but asks with the affected clients and users before it removes one", async () => {
    const cache = await setup();
    await userEvent.click(within(entry(orders.audience)).getByRole("button", { name: "Edit scopes" }));
    await userEvent.click(screen.getByRole("button", { name: "Add scope" }));
    await userEvent.type(screen.getByLabelText("Scopes 3"), "admin");
    await userEvent.click(screen.getByRole("button", { name: "Save scopes" }));
    await waitFor(() => expect(api.updateResource).toHaveBeenCalledWith("orders", { scopes: ["read", "write", "admin"] }));
    await waitFor(() => expect(screen.queryByRole("dialog")).not.toBeInTheDocument());
    expect(cache.getQueryData(["oauth-policy", "shop"])).toBeUndefined();

    vi.mocked(api.updateResource).mockClear();
    await userEvent.click(within(entry(orders.audience)).getByRole("button", { name: "Edit scopes" }));
    await userEvent.click(screen.getByRole("button", { name: "Remove scope 2" }));
    await userEvent.click(screen.getByRole("button", { name: "Save scopes" }));
    expect(api.updateResource).not.toHaveBeenCalled();
    const dialog = within(screen.getByRole("dialog", { name: "Remove write?" }));
    expect(await dialog.findByRole("link", { name: "Shop" })).toHaveAttribute("href", "/clients/shop?tab=permissions");
    expect(dialog.getByRole("link", { name: "Ada" })).toBeInTheDocument();
    expect(dialog.queryByRole("link", { name: "Reports" })).not.toBeInTheDocument();
    await userEvent.click(dialog.getByRole("button", { name: "Remove and save" }));
    await waitFor(() => expect(api.updateResource).toHaveBeenCalledWith("orders", { scopes: ["read"] }));
  });

  it.each([["Disable", () => expect(api.updateResource).toHaveBeenCalledWith("orders", { enabled: false })], ["Delete", () => expect(api.deleteResource).toHaveBeenCalledWith("orders")]])("%s waits for the affected clients and users, then for a confirmation", async (name, called) => {
    let answer!: (detail: ResourceDetail) => void;
    vi.mocked(api.resource).mockReturnValue(new Promise((resolve) => { answer = resolve; }));
    await setup();
    await userEvent.click(within(entry(orders.audience)).getByRole("button", { name }));
    const dialog = within(screen.getByRole("dialog", { name: `${name} https://orders.example?` }));
    expect(dialog.getByRole("button", { name })).toBeDisabled();
    answer(orders);
    expect(await dialog.findByRole("link", { name: "Reports" })).toBeInTheDocument();
    expect(api.updateResource).not.toHaveBeenCalled();
    expect(api.deleteResource).not.toHaveBeenCalled();
    await userEvent.click(dialog.getByRole("button", { name }));
    await waitFor(() => expect(screen.queryByRole("dialog")).not.toBeInTheDocument());
    called();
  });
});
