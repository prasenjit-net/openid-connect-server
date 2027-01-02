import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { createMemoryHistory, createRouter, RouterProvider } from "@tanstack/react-router";
import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { StrictMode } from "react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { AuthProvider } from "./context/AuthContext";
import { ToastProvider } from "./context/ToastContext";
import { api, ApiError, type Session, type User } from "./lib/api";
import { router } from "./router";

const ui = vi.hoisted(() => ({ appName: "Test App", defaultTheme: "auto", emailVerification: true }));
vi.mock("./context/ConfigContext", () => ({ useConfig: () => ({ ui, version: "1", startedAtMs: 0 }) }));
vi.mock("./context/ThemeContext", () => ({ useTheme: () => ({ mode: "light", setMode: vi.fn() }) }));

const admin: User = { id: "admin", name: "Admin", email: "admin@example.com", role: "admin", active: true, email_verified: true, createdAt: "2026-01-01", updatedAt: "2026-01-01" };
const person: User = { ...admin, id: "person", name: "Person", email: "person@example.com", role: "user", email_verified: false };
const session = (user: User): Session => ({ user, csrfToken: `csrf-${user.id}`, expiresAt: new Date(Date.now() + 3_600_000).toISOString() });
const signedOut = new ApiError("UNAUTHORIZED", 401, "Sign in");

function setup(path: string) {
  const testRouter = createRouter({ routeTree: router.routeTree, history: createMemoryHistory({ initialEntries: [path] }) });
  render(<StrictMode><QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}><ToastProvider><AuthProvider><RouterProvider router={testRouter} /></AuthProvider></ToastProvider></QueryClientProvider></StrictMode>);
  return testRouter;
}
async function signIn(email: string) {
  await userEvent.type(await screen.findByLabelText("Email"), email);
  await userEvent.type(screen.getByLabelText("Password"), "a long safe password");
  await userEvent.click(screen.getByRole("button", { name: "Sign in" }));
}

beforeEach(() => {
  ui.emailVerification = true;
  window.sessionStorage.clear();
  vi.spyOn(api, "session").mockResolvedValue(session(person));
});

describe("verification link", () => {
  it("is submitted once, with the security token, when already signed in", async () => {
    const calls: [string, RequestInit | undefined][] = [];
    vi.spyOn(window, "fetch").mockImplementation(async (path, init) => { calls.push([String(path), init]); return new Response(null, { status: 204 }); });
    setup("/verify-email#secret-token");
    expect(await screen.findByRole("heading", { name: "Your email is verified" })).toBeInTheDocument();
    expect(calls).toHaveLength(1);
    expect(calls[0][0]).toBe("/api/user/profile/email-verification/confirm");
    expect(calls[0][1]).toMatchObject({ body: JSON.stringify({ token: "secret-token" }), headers: { "X-CSRF-Token": "csrf-person" } });
  });
  it("finishes after sign-in without putting the token in an address", async () => {
    vi.mocked(api.session).mockRejectedValue(signedOut);
    vi.spyOn(api, "login").mockImplementation(async () => { vi.mocked(api.session).mockResolvedValue(session(person)); return session(person); });
    const confirm = vi.spyOn(api, "confirmEmailVerification").mockResolvedValue(undefined);
    const testRouter = setup("/verify-email#secret-token");
    await screen.findByRole("heading", { name: "Sign in" });
    expect(testRouter.state.location.href).toBe("/login?redirect=%2Fverify-email");
    expect(confirm).not.toHaveBeenCalled();
    await signIn(person.email);
    expect(await screen.findByRole("heading", { name: "Your email is verified" })).toBeInTheDocument();
    expect(confirm).toHaveBeenCalledExactlyOnceWith("secret-token");
  });
  it("offers to switch accounts and then uses the same link", async () => {
    vi.mocked(api.session).mockResolvedValue(session(admin));
    const confirm = vi.spyOn(api, "confirmEmailVerification").mockRejectedValueOnce(new ApiError("WRONG_ACCOUNT", 403, "Another account")).mockResolvedValue(undefined);
    const logout = vi.spyOn(api, "logout").mockImplementation(async () => { vi.mocked(api.session).mockRejectedValue(signedOut); });
    vi.spyOn(api, "login").mockImplementation(async () => { vi.mocked(api.session).mockResolvedValue(session(person)); return session(person); });
    setup("/verify-email#secret-token");
    expect(await screen.findByRole("heading", { name: "This link is for another account" })).toBeInTheDocument();
    expect(screen.getByRole("alert")).toHaveTextContent("admin@example.com");
    await userEvent.click(screen.getByRole("button", { name: "Sign in to another account" }));
    expect(logout).toHaveBeenCalledOnce();
    await signIn(person.email);
    expect(await screen.findByRole("heading", { name: "Your email is verified" })).toBeInTheDocument();
    expect(confirm.mock.calls).toEqual([["secret-token"], ["secret-token"]]);
  });
  it("says how to get a new link when this one is invalid or missing", async () => {
    vi.spyOn(api, "confirmEmailVerification").mockRejectedValue(new ApiError("INVALID_VERIFICATION_LINK", 400, "Invalid"));
    setup("/verify-email#old-token");
    expect(await screen.findByRole("alert")).toHaveTextContent('choose "Verify email" on your profile page');
    expect(screen.getByRole("link", { name: "Go to your profile" })).toHaveAttribute("href", "/profile");
  });
  it("can be tried again after a temporary failure", async () => {
    vi.spyOn(api, "confirmEmailVerification").mockRejectedValueOnce(new ApiError("NETWORK", 0, "Cannot reach the server")).mockResolvedValue(undefined);
    setup("/verify-email#secret-token");
    await userEvent.click(await screen.findByRole("button", { name: "Try again" }));
    expect(await screen.findByRole("heading", { name: "Your email is verified" })).toBeInTheDocument();
  });
});

describe("profile", () => {
  it("sends a link while the email is not verified", async () => {
    const send = vi.spyOn(api, "sendEmailVerification").mockResolvedValue({ status: "accepted" });
    setup("/profile");
    await userEvent.click(await screen.findByRole("button", { name: "Verify email" }));
    expect(send).toHaveBeenCalledOnce();
    expect(await screen.findByText(/A verification link is being emailed to/)).toHaveTextContent("person@example.com");
  });
  it("does not offer it for a verified email", async () => {
    vi.mocked(api.session).mockResolvedValue(session(admin));
    setup("/profile");
    await screen.findByRole("heading", { name: "Change password" });
    expect(screen.queryByRole("button", { name: "Verify email" })).not.toBeInTheDocument();
  });
  it("explains why it is disabled when email is not configured", async () => {
    ui.emailVerification = false;
    setup("/profile");
    expect(await screen.findByRole("button", { name: "Verify email" })).toBeDisabled();
    expect(screen.getByText(/email is not configured/)).toBeInTheDocument();
  });
});

describe("administrator", () => {
  let current: User;
  beforeEach(() => {
    current = person;
    vi.mocked(api.session).mockResolvedValue(session(admin));
    vi.spyOn(api, "user").mockImplementation(async (id) => id === "admin" ? admin : current);
    vi.spyOn(api, "access").mockResolvedValue({ access: [], total: 0, page: 1, pageSize: 10, refreshEnabled: true });
    vi.spyOn(api, "sessions").mockResolvedValue({ records: [], total: 0, page: 1, pageSize: 10 });
  });
  it("is warned even if the email was verified after the page loaded", async () => {
    const send = vi.spyOn(api, "sendUserEmailVerification").mockImplementation(async () => { current = person; return { status: "accepted" }; });
    setup("/users/person");
    const open = await screen.findByRole("button", { name: "Send verification email" });
    current = { ...person, email_verified: true };
    await userEvent.click(open);
    expect(await screen.findByRole("alertdialog")).toHaveTextContent("becomes unverified right away");
    expect(send).not.toHaveBeenCalled();
    await userEvent.click(screen.getByRole("button", { name: "Mark unverified and send link" }));
    expect(send).toHaveBeenCalledWith("person");
    expect(await screen.findByText(/is being emailed to person@example.com/)).toBeInTheDocument();
    await waitFor(() => expect(screen.getByLabelText("Email verified")).not.toBeChecked());
  });
  it("does not save a verification status that was not changed, or was changed before sending a link", async () => {
    vi.spyOn(api, "sendUserEmailVerification").mockResolvedValue({ status: "accepted" });
    const update = vi.spyOn(api, "updateUser").mockImplementation(async () => current);
    setup("/users/person");
    const box = await screen.findByLabelText("Email verified");
    const save = () => userEvent.click(screen.getByRole("button", { name: "Save changes" }));
    await save();
    expect(update.mock.lastCall?.[1].email_verified).toBeUndefined();
    await userEvent.click(box);
    expect(box).toBeChecked();
    await userEvent.click(screen.getByRole("button", { name: "Send verification email" }));
    await userEvent.click(within(await screen.findByRole("alertdialog")).getByRole("button", { name: "Send link" }));
    await waitFor(() => expect(box).not.toBeChecked());
    await save();
    expect(update.mock.lastCall?.[1].email_verified).toBeUndefined();
    await userEvent.click(box);
    await save();
    expect(update.mock.lastCall?.[1].email_verified).toBe(true);
  });
  it("cannot send one to a disabled account", async () => {
    current = { ...person, active: false };
    setup("/users/person");
    expect(await screen.findByRole("button", { name: "Send verification email" })).toBeDisabled();
    expect(screen.getByText(/Enable it before sending a verification email/)).toBeInTheDocument();
  });
  it("is not offered it for their own account", async () => {
    setup("/users/admin");
    await screen.findByRole("heading", { name: "Delete user" });
    expect(screen.queryByRole("button", { name: "Send verification email" })).not.toBeInTheDocument();
  });
});
