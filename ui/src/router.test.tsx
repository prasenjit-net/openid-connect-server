import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { createMemoryHistory, createRouter, RouterProvider } from "@tanstack/react-router";
import { act, render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { ThemeProvider } from "./context/ThemeContext";
import { ToastProvider } from "./context/ToastContext";
import NotFoundPage from "./pages/NotFound";
import { router } from "./router";

const auth = vi.hoisted(() => ({ role: "user" }));
vi.mock("./context/AuthContext", () => ({
  useAuth: () => ({ user: { id: "user-1", name: "Test User", email: "test@example.com", role: auth.role, active: true }, loading: false, error: null, logout: vi.fn(), refresh: vi.fn() }),
}));
vi.mock("./context/ConfigContext", () => ({
  useConfig: () => ({
    ui: { appName: "OpenID Connect Server", tagline: "Administration", defaultTheme: "auto", repoUrl: null },
    version: "1.0.0", startedAtMs: 0,
  }),
}));

function renderRoute(path: string) {
  const testRouter = createRouter({
    routeTree: router.routeTree,
    history: createMemoryHistory({ initialEntries: [path] }),
    defaultNotFoundComponent: NotFoundPage,
  });
  render(
    <QueryClientProvider client={new QueryClient()}>
      <ToastProvider><ThemeProvider><RouterProvider router={testRouter} /></ThemeProvider></ToastProvider>
    </QueryClientProvider>,
  );
  return testRouter;
}

function navLabels() {
  return within(screen.getByRole("navigation")).getAllByRole("link").map((link) => link.textContent);
}

describe("routes for regular users", () => {
  beforeEach(() => { auth.role = "user"; });

  it.each(["/", "/dashboard"])("sends %s to the profile page", async (path) => {
    const testRouter = renderRoute(path);
    expect(await screen.findByRole("heading", { name: "Change password" })).toBeInTheDocument();
    expect(testRouter.state.location.pathname).toBe("/profile");
    expect(navLabels()).toEqual(["Your sessions", "My profile"]);
  });

  it("denies access to server metadata", async () => {
    renderRoute("/metadata");
    expect(await screen.findByRole("heading", { name: "Access denied" })).toBeInTheDocument();
  });

  it("denies access to settings and links to the profile", async () => {
    const testRouter = renderRoute("/settings");
    expect(await screen.findByRole("heading", { name: "Access denied" })).toBeInTheDocument();
    expect(screen.queryByRole("heading", { name: "Appearance" })).not.toBeInTheDocument();
    await userEvent.click(screen.getByRole("link", { name: "Go to my profile" }));
    expect(await screen.findByRole("heading", { name: "Change password" })).toBeInTheDocument();
    expect(testRouter.state.location.pathname).toBe("/profile");
  });

  it.each(["/certificates/unknown", "/components"])("shows 404 for removed route %s", async (path) => {
    renderRoute(path);
    expect(await screen.findByRole("heading", { name: "Page not found" })).toBeInTheDocument();
    expect(screen.getByRole("link", { name: "Go to my profile" })).toBeInTheDocument();
  });
});

describe("routes for admins", () => {
  beforeEach(() => { auth.role = "admin"; });

  it("opens settings directly and shows the full navigation", async () => {
    renderRoute("/settings");
    expect(await screen.findByRole("heading", { name: "Appearance" })).toBeInTheDocument();
    expect(navLabels()).toEqual(["Overview", "Clients", "Users", "Audit log", "Server metadata", "Settings", "Your sessions", "My profile"]);
  });

  it("opens the activity menu, and marks where you are", async () => {
    const testRouter = renderRoute("/settings");
    const menu = await screen.findByRole("button", { name: "Activity" });
    expect(menu).toHaveAttribute("aria-expanded", "false");
    await userEvent.click(menu);
    expect(navLabels().slice(3, 13)).toEqual(["Sign-ins", "Provider sessions", "Known app sessions", "Logout events", "Transactions", "Authorization codes", "Access tokens", "Consents", "Refresh tokens", "Initial access tokens"]);
    await userEvent.click(screen.getByRole("link", { name: "Consents" }));
    expect(await screen.findByRole("heading", { level: 1, name: "Consents" })).toBeInTheDocument();
    expect(testRouter.state.location.pathname).toBe("/activity/consents");
    expect(screen.getByRole("link", { name: "Consents" })).toHaveAttribute("aria-current", "page");
    await userEvent.click(menu);
    expect(screen.queryByRole("link", { name: "Consents" })).not.toBeInTheDocument();
    expect(localStorage.getItem("openid-connect-server-menu-activity")).toBe("closed");
  });

  it("unfolds the activity menu on arrival from elsewhere, and leaves it folded after a reload", async () => {
    localStorage.setItem("openid-connect-server-menu-activity", "closed");
    const testRouter = renderRoute("/activity/tokens");
    const menu = await screen.findByRole("button", { name: "Activity" });
    expect(menu).toHaveAttribute("aria-expanded", "false");
    await act(() => testRouter.navigate({ to: "/settings" }));
    await act(() => testRouter.navigate({ to: "/activity/codes" }));
    expect(menu).toHaveAttribute("aria-expanded", "true");
  });

  it("opens the activity menu beside the icon-only sidebar", async () => {
    localStorage.setItem("openid-connect-server-sidebar", "collapsed");
    renderRoute("/activity/tokens");
    const menu = await screen.findByRole("button", { name: "Activity" });
    expect(menu).toHaveAttribute("aria-expanded", "false");
    await userEvent.click(menu);
    expect(screen.getByRole("link", { name: "Access tokens" })).toHaveAttribute("aria-current", "page");
    await userEvent.keyboard("{Escape}");
    expect(menu).toHaveAttribute("aria-expanded", "false");
    expect(menu).toHaveFocus();
    await userEvent.click(menu);
    await userEvent.click(screen.getByRole("link", { name: "Transactions" }));
    expect(await screen.findByRole("heading", { level: 1, name: "Transactions" })).toBeInTheDocument();
    expect(menu).toHaveAttribute("aria-expanded", "false");
  });

  it("sends /activity to the sign-ins", async () => {
    const testRouter = renderRoute("/activity");
    expect(await screen.findByRole("heading", { level: 1, name: "Sign-ins" })).toBeInTheDocument();
    expect(testRouter.state.location.pathname).toBe("/activity/access");
  });

  it("keeps the colours chosen in this browser", async () => {
    renderRoute("/settings");
    await userEvent.click(await screen.findByRole("button", { name: "Cobalt and sunflower" }));
    expect(document.documentElement.dataset.palette).toBe("cobalt");
    expect(screen.getByText("theme: cobalt")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: /Petrol and salmon.*Server default/ })).toHaveAttribute("aria-pressed", "false");
    await userEvent.click(within(screen.getByRole("navigation")).getByRole("link", { name: "My profile" }));
    await screen.findByRole("heading", { name: "Change password" });
    expect(document.documentElement.dataset.palette).toBe("cobalt");
    expect(localStorage.getItem("openid-connect-server-palette")).toBe("cobalt");
  });

  it("keeps the dashboard at / and supports its previous URL", async () => {
    const testRouter = renderRoute("/dashboard");
    expect(await screen.findByRole("heading", { name: "Overview" })).toBeInTheDocument();
    expect(testRouter.state.location.pathname).toBe("/");
  });
});
