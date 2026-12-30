import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { createMemoryHistory, createRouter, RouterProvider } from "@tanstack/react-router";
import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { AuthProvider } from "./context/AuthContext";
import { ToastProvider } from "./context/ToastContext";
import { api, ApiError, type Session } from "./lib/api";
import { router } from "./router";

const ui = vi.hoisted(() => ({ appName: "Test App", defaultTheme: "auto", selfRegistration: true }));
vi.mock("./context/ConfigContext", () => ({ useConfig: () => ({ ui, version: "1", startedAtMs: 0 }) }));
vi.mock("./context/ThemeContext", () => ({ useTheme: () => ({ mode: "light", setMode: vi.fn() }) }));

const target = "/oidc/continue?tx=abc123";
const password = "a long safe password";
const session: Session = { user: { id: "new", name: "New", email: "new@example.com", role: "user", active: true, createdAt: "2026-01-01", updatedAt: "2026-01-01" }, csrfToken: "csrf", expiresAt: new Date(Date.now() + 3_600_000).toISOString() };
function setup(path: string, hash = "") {
  const testRouter = createRouter({ routeTree: router.routeTree, history: createMemoryHistory({ initialEntries: [`${path}?redirect=${encodeURIComponent(target)}${hash}`] }) });
  render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}><ToastProvider><AuthProvider><RouterProvider router={testRouter} /></AuthProvider></ToastProvider></QueryClientProvider>);
  return testRouter;
}
async function fill(confirm = password) {
  await userEvent.type(await screen.findByLabelText("Name"), "New");
  await userEvent.type(screen.getByLabelText("Email"), "new@example.com");
  await userEvent.type(screen.getByLabelText("Password"), password);
  await userEvent.type(screen.getByLabelText("Confirm password"), confirm);
  await userEvent.click(screen.getByRole("button", { name: "Create account" }));
}
beforeEach(() => {
  ui.selfRegistration = true;
  vi.spyOn(api, "session").mockRejectedValue(new ApiError("UNAUTHORIZED", 401, "Sign in"));
  vi.spyOn(api, "authorization").mockResolvedValue({ status: "consent_required", clientName: "Demo", scopes: [] });
});

describe("self-registration", () => {
  it("is not offered when the server does not allow it", async () => {
    ui.selfRegistration = false;
    setup("/login");
    expect(await screen.findByText("Need an account? Contact your administrator.")).toBeInTheDocument();
    expect(screen.queryByRole("link", { name: "Create one" })).not.toBeInTheDocument();
  });
  it("asks the user to check their email when verification is required", async () => {
    const create = vi.spyOn(api, "createAccount").mockResolvedValue({ status: "verification_required" });
    setup("/login");
    await userEvent.click(await screen.findByRole("link", { name: "Create one" }));
    await fill();
    expect(await screen.findByRole("heading", { name: "Check your email" })).toBeInTheDocument();
    expect(create).toHaveBeenCalledWith({ name: "New", email: "new@example.com", password, redirect: target });
  });
  it("signs in and continues when verification is not required", async () => {
    vi.spyOn(api, "createAccount").mockResolvedValue(session);
    const testRouter = setup("/create-account");
    await fill();
    expect(await screen.findByRole("button", { name: "Approve" })).toBeInTheDocument();
    expect(testRouter.state.location.href).toBe(target);
  });
  it("does not submit passwords that differ", async () => {
    const create = vi.spyOn(api, "createAccount");
    setup("/create-account");
    await fill("another long password");
    expect(await screen.findByRole("alert")).toHaveTextContent("Passwords do not match.");
    expect(create).not.toHaveBeenCalled();
  });
  it("confirms with the link and password, then continues", async () => {
    const confirm = vi.spyOn(api, "confirmAccount").mockRejectedValueOnce(new ApiError("INCORRECT_PASSWORD", 400, "Wrong password")).mockResolvedValue(session);
    const testRouter = setup("/confirm-account", "#secret-token");
    await userEvent.type(await screen.findByLabelText("Password"), password);
    await userEvent.click(screen.getByRole("button", { name: "Confirm and sign in" }));
    expect(await screen.findByRole("alert")).toHaveTextContent("Wrong password");
    await userEvent.click(screen.getByRole("button", { name: "Confirm and sign in" }));
    expect(await screen.findByRole("button", { name: "Approve" })).toBeInTheDocument();
    expect(testRouter.state.location.href).toBe(target);
    expect(confirm).toHaveBeenLastCalledWith("secret-token", password);
  });
  it("explains a link that no longer works", async () => {
    vi.spyOn(api, "confirmAccount").mockRejectedValue(new ApiError("INVALID_CONFIRMATION_LINK", 400, "Invalid"));
    setup("/confirm-account", "#old");
    await userEvent.type(await screen.findByLabelText("Password"), password);
    await userEvent.click(screen.getByRole("button", { name: "Confirm and sign in" }));
    expect(await screen.findByRole("heading", { name: "This link no longer works" })).toBeInTheDocument();
  });
});
