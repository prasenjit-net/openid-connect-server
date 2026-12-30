import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { createMemoryHistory, createRouter, RouterProvider } from "@tanstack/react-router";
import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { AuthProvider } from "./context/AuthContext";
import { ToastProvider } from "./context/ToastContext";
import { api, ApiError } from "./lib/api";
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
    await userEvent.type(await screen.findByLabelText("Email"), "person@example.com");
    await userEvent.click(screen.getByRole("button", { name: "Email me a reset link" }));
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
