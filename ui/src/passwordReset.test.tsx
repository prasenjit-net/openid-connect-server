import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { createMemoryHistory, createRouter, RouterProvider } from "@tanstack/react-router";
import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { AuthProvider } from "./context/AuthContext";
import { ToastProvider } from "./context/ToastContext";
import { api, ApiError, type User } from "./lib/api";
import { router } from "./router";

const ui = vi.hoisted(() => ({ appName: "Test App", defaultTheme: "auto", passwordReset: true }));
vi.mock("./context/ConfigContext", () => ({ useConfig: () => ({ ui, version: "1", startedAtMs: 0 }) }));
vi.mock("./context/ThemeContext", () => ({ useTheme: () => ({ mode: "light", setMode: vi.fn() }) }));

const target = "/oidc/continue?tx=abc123";
const withRedirect = (path: string) => `${path}?redirect=${encodeURIComponent(target)}`;
function setup(path: string) {
  const testRouter = createRouter({ routeTree: router.routeTree, history: createMemoryHistory({ initialEntries: [path] }) });
  render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}><ToastProvider><AuthProvider><RouterProvider router={testRouter} /></AuthProvider></ToastProvider></QueryClientProvider>);
  return testRouter;
}
async function choose(password: string, confirm = password) {
  await userEvent.type(await screen.findByLabelText("New password"), password);
  await userEvent.type(screen.getByLabelText("Confirm new password"), confirm);
  await userEvent.click(screen.getByRole("button", { name: "Change password" }));
}

beforeEach(() => {
  ui.passwordReset = true;
  vi.spyOn(api, "session").mockRejectedValue(new ApiError("UNAUTHORIZED", 401, "Sign in"));
});

describe("password reset", () => {
  it("offers a reset only when the server can send email", async () => {
    ui.passwordReset = false;
    setup("/login");
    await screen.findByRole("heading", { name: "Sign in" });
    expect(screen.queryByRole("link", { name: "Forgot password?" })).not.toBeInTheDocument();
  });
  it("requests a link and keeps the application to return to", async () => {
    const request = vi.spyOn(api, "requestPasswordReset").mockResolvedValue({ status: "accepted" });
    setup(withRedirect("/login"));
    await userEvent.click(await screen.findByRole("link", { name: "Forgot password?" }));
    // The sign-in page, which stays until this one has loaded, has an Email field too.
    const send = await screen.findByRole("button", { name: "Email me a reset link" });
    await userEvent.type(screen.getByLabelText("Email"), "person@example.com");
    await userEvent.click(send);
    expect(await screen.findByRole("heading", { name: "Check your email" })).toBeInTheDocument();
    expect(request).toHaveBeenCalledWith("person@example.com", target);
  });
  it("sets a new password and returns to sign-in with the same destination", async () => {
    const reset = vi.spyOn(api, "resetPassword").mockResolvedValue(undefined);
    const testRouter = setup(`${withRedirect("/reset-password")}#secret-token`);
    await choose("a long safe password", "a different password");
    expect(await screen.findByRole("alert")).toHaveTextContent("Passwords do not match.");
    expect(reset).not.toHaveBeenCalled();
    await userEvent.clear(screen.getByLabelText("New password"));
    await userEvent.clear(screen.getByLabelText("Confirm new password"));
    await choose("a long safe password");
    await waitFor(() => expect(testRouter.state.location.pathname).toBe("/login"));
    expect(reset).toHaveBeenCalledWith("secret-token", "a long safe password");
    expect(testRouter.state.location.search).toEqual({ redirect: target });
    expect(testRouter.state.location.hash).toBe("");
  });
  it("offers a new link when this one is used, expired, or missing", async () => {
    vi.spyOn(api, "resetPassword").mockRejectedValue(new ApiError("INVALID_RESET_LINK", 400, "Invalid"));
    setup("/reset-password#old-token");
    await choose("a long safe password");
    expect(await screen.findByRole("link", { name: "Request a new link" })).toBeInTheDocument();
  });
  it("does not show the form without a token", async () => {
    setup("/reset-password");
    expect(await screen.findByRole("heading", { name: "This link no longer works" })).toBeInTheDocument();
    expect(screen.queryByLabelText("New password")).not.toBeInTheDocument();
  });
});

describe("administrator password reset", () => {
  const admin: User = { id: "admin", name: "Admin", email: "admin@example.com", role: "admin", active: true, createdAt: "2026-01-01", updatedAt: "2026-01-01" };
  const person: User = { ...admin, id: "person", name: "Person", email: "person@example.com", role: "user" };
  beforeEach(() => {
    vi.spyOn(api, "session").mockResolvedValue({ user: admin, csrfToken: "csrf", expiresAt: new Date(Date.now() + 3_600_000).toISOString() });
    vi.spyOn(api, "user").mockImplementation(async (id) => id === "admin" ? admin : person);
    vi.spyOn(api, "access").mockResolvedValue({ access: [], total: 0, page: 1, pageSize: 10, refreshEnabled: true });
    vi.spyOn(api, "sessions").mockResolvedValue({ records: [], total: 0, page: 1, pageSize: 10 });
  });
  it("warns about signing the user out before sending", async () => {
    const send = vi.spyOn(api, "sendPasswordReset").mockResolvedValue({ status: "accepted" });
    setup("/users/person");
    await userEvent.click(await screen.findByRole("button", { name: "Send password reset" }));
    expect(screen.getByRole("alertdialog")).toHaveTextContent("signs them out of all devices");
    expect(send).not.toHaveBeenCalled();
    await userEvent.click(screen.getByRole("button", { name: "Sign out and send link" }));
    expect(send).toHaveBeenCalledWith("person");
    expect(await screen.findByText(/A reset link is being emailed to person@example.com/)).toBeInTheDocument();
  });
  it("is disabled with a reason when email is not configured", async () => {
    ui.passwordReset = false;
    setup("/users/person");
    expect(await screen.findByRole("button", { name: "Send password reset" })).toBeDisabled();
    expect(screen.getByText("Configure email on the server to send password resets.")).toBeInTheDocument();
  });
  it("is not offered for the administrator's own account", async () => {
    setup("/users/admin");
    await screen.findByRole("heading", { name: "Delete user" });
    expect(screen.queryByRole("button", { name: "Send password reset" })).not.toBeInTheDocument();
  });
});
