import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { createMemoryHistory, createRouter, RouterProvider } from "@tanstack/react-router";
import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { AuthProvider } from "./context/AuthContext";
import { ToastProvider } from "./context/ToastContext";
import { api, ApiError } from "./lib/api";
import type { KeyList, SigningKey } from "./lib/keys";
import { router } from "./router";

vi.mock("./context/ConfigContext", () => ({ useConfig: () => ({ ui: { appName: "Test App", defaultTheme: "auto" }, version: "1", startedAtMs: 0 }) }));
vi.mock("./context/ThemeContext", () => ({ useTheme: () => ({ mode: "light", setMode: vi.fn() }) }));
const current: SigningKey = { kid: "current-key-id", label: "Current", createdAt: "2026-06-01T00:00:00Z", notAfter: "2099-01-01T00:00:00Z", retired: false, purposes: ["id_token"], algorithm: "RS256", bits: 3072, jwk: { kid: "current-key-id" }, publicKey: "public-pem", certificate: "certificate-pem" };
const keys: KeyList = {
  signing: { enabled: true, tokenSeconds: 300, keys: [
    current,
    { ...current, kid: "logout-key-id", label: "Logout", purposes: ["logout_token"] },
    { ...current, kid: "spare-key-id", label: "Spare", purposes: [] },
    { ...current, kid: "retired-key-id", label: undefined, purposes: [], retired: true, retiredAt: new Date().toISOString() },
    { ...current, kid: "expired-key-id", label: "Expired one", purposes: [], retired: true, retiredAt: "2020-01-01T00:00:00Z", notAfter: "2021-01-01T00:00:00Z" },
  ] },
  encryption: { unencrypted: 0, keys: [
    { id: "enc-active", label: "Vault", createdAt: "2026-06-01T00:00:00Z", active: true, secrets: 3 },
    { id: "enc-left", label: "Left over", createdAt: "2026-05-01T00:00:00Z", retiredAt: "2026-06-01T00:00:00Z", active: false, secrets: 1 },
    { id: "enc-old", label: "Old vault", createdAt: "2026-04-01T00:00:00Z", retiredAt: "2026-05-01T00:00:00Z", active: false, secrets: 0 },
  ] },
};
const entry = (name: string) => within(screen.getByRole("heading", { name: new RegExp(`^${name}`), level: 3 }).closest("li")!);
const button = (name: string) => screen.getByRole("button", { name });
async function setup(list = keys) {
  vi.spyOn(api, "keys").mockResolvedValue(list);
  const testRouter = createRouter({ routeTree: router.routeTree, history: createMemoryHistory({ initialEntries: ["/keys"] }) });
  render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}><ToastProvider><AuthProvider><RouterProvider router={testRouter} /></AuthProvider></ToastProvider></QueryClientProvider>);
  await screen.findByRole("heading", { name: "Encryption keys" });
  return userEvent.setup();
}
beforeEach(() => {
  Object.defineProperty(HTMLDialogElement.prototype, "showModal", { configurable: true, value: function(this: HTMLDialogElement) { this.setAttribute("open", ""); } });
  vi.spyOn(api, "session").mockResolvedValue({ user: { id: "admin", name: "Admin", email: "admin@example.com", role: "admin", active: true, createdAt: "2026-01-01", updatedAt: "2026-01-01" }, csrfToken: "csrf", expiresAt: "2099-01-01" });
  for (const name of ["createSigningKey", "rotateSigningKey", "assignSigningKey", "createEncryptionKey", "assignEncryptionKey"] as const) vi.spyOn(api, name).mockResolvedValue({ id: "new" });
  vi.spyOn(api, "deleteSigningKey").mockResolvedValue(undefined);
  vi.spyOn(api, "deleteEncryptionKey").mockResolvedValue(undefined);
});

describe("Keys", () => {
  it("shows what each key does and offers only what is possible", async () => {
    await setup();
    expect(screen.getByRole("heading", { name: "Keys", level: 1 })).toBeInTheDocument();
    const offered = (name: string) => entry(name).getAllByRole("button").map((b) => b.textContent).filter((text) => /^(Rotate|Assign|Delete)$/.test(text ?? ""));
    expect(entry("Current").getByText("ID tokens")).toBeInTheDocument();
    expect(offered("Current")).toEqual(["Rotate", "Assign"]);
    expect(entry("Spare").getByText("Ready")).toBeInTheDocument();
    expect(offered("Spare")).toEqual(["Assign", "Delete"]);
    expect(entry("Key retired-").getByText("Retired", { selector: "h3 *" })).toBeInTheDocument();
    expect(offered("Expired one")).toEqual(["Delete"]);
    expect(offered("Vault")).toEqual(["Rotate"]);
    expect(entry("Vault").getByText("Encrypts 3 client secrets")).toBeInTheDocument();
    expect(offered("Left over")).toEqual(["Assign"]);
    expect(offered("Old vault")).toEqual(["Assign", "Delete"]);
  });

  it("adds a signing key with a name and a job", async () => {
    const user = await setup();
    await user.click(button("Add signing key"));
    await user.type(screen.getByLabelText(/^Name/), " 2027 ");
    await user.click(screen.getByRole("checkbox", { name: /Logout tokens/ }));
    await user.click(button("Add key"));
    expect(api.createSigningKey).toHaveBeenCalledWith({ label: "2027", purposes: ["logout_token"] });
    expect(await screen.findByText("Signing key added.")).toBeInTheDocument();
    await waitFor(() => expect(api.keys).toHaveBeenCalledTimes(2));
  });

  it("assigns only jobs that the key does not have", async () => {
    const user = await setup();
    await user.click(button("Assign Current"));
    expect(screen.getAllByRole("checkbox")).toHaveLength(1);
    expect(button("Assign")).toBeDisabled();
    await user.click(screen.getByRole("checkbox", { name: /Logout tokens/ }));
    await user.click(button("Assign"));
    expect(api.assignSigningKey).toHaveBeenCalledWith("current-key-id", ["logout_token"]);
  });

  it("rotates a signing key", async () => {
    const user = await setup();
    await user.click(button("Rotate Current"));
    expect(screen.getByText(/takes over its work: ID tokens\./)).toBeInTheDocument();
    await user.click(button("Rotate"));
    expect(api.rotateSigningKey).toHaveBeenCalledWith("current-key-id", "");
  });

  it("warns when tokens of a deleted key may still be valid, and shows a refusal", async () => {
    vi.mocked(api.deleteSigningKey).mockRejectedValue(new ApiError("KEY_IN_USE", 409, "This key is in use."));
    const user = await setup();
    await user.click(button("Delete Key retired-"));
    expect(screen.getByText(/can be valid until/)).toBeInTheDocument();
    await user.click(button("Delete"));
    expect(await screen.findByText("This key is in use.")).toBeInTheDocument();
    await user.click(button("Cancel"));
    await user.click(button("Delete Spare"));
    expect(screen.queryByText(/can be valid until/)).not.toBeInTheDocument();
  });

  it("rotates, assigns and deletes encryption keys", async () => {
    const user = await setup();
    await user.click(button("Rotate Vault"));
    await user.click(button("Rotate"));
    expect(api.createEncryptionKey).toHaveBeenCalledWith({ label: "", use: true });
    await user.click(button("Assign Left over"));
    await user.click(button("Assign"));
    expect(api.assignEncryptionKey).toHaveBeenCalledWith("enc-left");
    await user.click(button("Delete Old vault"));
    expect(screen.getByText(/older backups/)).toBeInTheDocument();
    await user.click(button("Delete"));
    expect(api.deleteEncryptionKey).toHaveBeenCalledWith("enc-old");
  });

  it("offers to encrypt secrets that are stored as plain text", async () => {
    const user = await setup({ ...keys, encryption: { ...keys.encryption, unencrypted: 2 } });
    expect(screen.getByText("2 client secrets are not encrypted.")).toBeInTheDocument();
    await user.click(button("Encrypt now"));
    expect(api.assignEncryptionKey).toHaveBeenCalledWith("enc-active");
  });

  it("encrypts them with a first key if there is none, also without OpenID Connect", async () => {
    const user = await setup({ signing: { enabled: false, keys: [], tokenSeconds: 300 }, encryption: { keys: [], unencrypted: 1 } });
    expect(screen.getByText(/OpenID Connect is off/)).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Add signing key" })).not.toBeInTheDocument();
    await user.click(button("Encrypt now"));
    expect(api.createEncryptionKey).toHaveBeenCalledWith({ label: "", use: true });
  });
});
