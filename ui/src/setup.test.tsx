import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it, vi } from "vitest";
import App from "./App";
import { api, ApiError, type ServerConfig } from "./lib/api";
import { queryClient } from "./lib/queryClient";
import { router } from "./router";

const password = "a long safe password";
const ready: ServerConfig = { ui: { appName: "Test App", tagline: "", defaultTheme: "light" }, version: "1", startedAtMs: 0 };
const setupConfig = (canSaveSettings: boolean, oidcEnabled = false): ServerConfig => ({ ...ready, setup: { canSaveSettings, oidcEnabled } });

const next = () => userEvent.click(screen.getByRole("button", { name: "Continue" }));
/** Enters the code and the administrator, up to the last button of that step. */
async function fill(confirm = password) {
  await userEvent.type(await screen.findByLabelText("Setup code"), "ABCDE-12345");
  await next();
  await userEvent.type(screen.getByLabelText("Email"), "admin@example.com");
  await userEvent.type(screen.getByLabelText("Password"), password);
  await userEvent.type(screen.getByLabelText("Confirm password"), confirm);
}
const submit = () => userEvent.click(screen.getByRole("button", { name: "Finish setup" }));

beforeEach(() => {
  queryClient.clear();
  window.matchMedia ??= vi.fn().mockReturnValue({ matches: false, addEventListener: vi.fn(), removeEventListener: vi.fn() });
  vi.spyOn(api, "session").mockRejectedValue(new ApiError("UNAUTHORIZED", 401, "Sign in"));
});

describe("setup", () => {
  it("creates the administrator and then opens the sign-in page", async () => {
    const config = vi.spyOn(api, "config").mockResolvedValue(setupConfig(false, true));
    const setup = vi.spyOn(api, "setup").mockImplementation(async () => { config.mockResolvedValue(ready); });
    render(<App />);
    await fill();
    expect(screen.queryByText("Features")).not.toBeInTheDocument();
    expect(api.session).not.toHaveBeenCalled();
    await submit();
    expect(await screen.findByRole("heading", { name: "Sign in" })).toBeInTheDocument();
    expect(router.state.location.pathname).toBe("/login");
    expect(setup).toHaveBeenCalledWith({ code: "ABCDE-12345", name: "Administrator", email: "admin@example.com", password });
  });
  it("sends the optional settings", async () => {
    vi.spyOn(api, "config").mockResolvedValue(setupConfig(true));
    const setup = vi.spyOn(api, "setup").mockResolvedValue(undefined);
    render(<App />);
    await fill();
    await next();
    expect(screen.queryByLabelText("Refresh tokens")).not.toBeInTheDocument();
    await userEvent.click(screen.getByLabelText("OpenID Connect"));
    await userEvent.click(screen.getByLabelText("Refresh tokens"));
    await userEvent.type(screen.getByLabelText("API audience"), "https://api.example.com");
    await userEvent.type(screen.getByLabelText("API scopes"), "items:read, items:write");
    await submit();
    await waitFor(() => expect(setup).toHaveBeenCalledWith(expect.objectContaining({ settings: { oidc: true, registration: false, refreshTokens: true, passwordGrant: false, audience: "https://api.example.com", scopes: ["items:read", "items:write"] } })));
  });
  it("does not submit passwords that differ", async () => {
    vi.spyOn(api, "config").mockResolvedValue(setupConfig(false));
    const setup = vi.spyOn(api, "setup").mockResolvedValue(undefined);
    render(<App />);
    await fill("something else entirely");
    await submit();
    expect(await screen.findByRole("alert")).toHaveTextContent("Passwords do not match.");
    expect(setup).not.toHaveBeenCalled();
  });
  it("returns to the setup code when it is wrong, and keeps the rest", async () => {
    vi.spyOn(api, "config").mockResolvedValue(setupConfig(false));
    vi.spyOn(api, "setup").mockRejectedValue(new ApiError("INVALID_SETUP_CODE", 403, "The setup code is incorrect."));
    render(<App />);
    await fill();
    await submit();
    expect(await screen.findByRole("alert")).toHaveTextContent("The setup code is incorrect.");
    expect(screen.getByLabelText("Setup code")).toHaveValue("ABCDE-12345");
    await next();
    expect(screen.queryByRole("alert")).not.toBeInTheDocument();
    expect(screen.getByLabelText("Password")).toHaveValue(password);
  });
  it("opens the sign-in page when someone else finished setup", async () => {
    const config = vi.spyOn(api, "config").mockResolvedValue(setupConfig(false));
    vi.spyOn(api, "setup").mockImplementation(async () => { config.mockResolvedValue(ready); throw new ApiError("ALREADY_SET_UP", 409, "Already set up."); });
    render(<App />);
    await fill();
    await submit();
    expect(await screen.findByRole("heading", { name: "Sign in" })).toBeInTheDocument();
  });
});
