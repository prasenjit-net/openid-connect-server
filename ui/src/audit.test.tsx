import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { createMemoryHistory, createRouter, RouterProvider } from "@tanstack/react-router";
import { fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { AuthProvider } from "./context/AuthContext";
import { ToastProvider } from "./context/ToastContext";
import { api, ApiError, type User } from "./lib/api";
import { auditParams, localDay, retentionText, type AuditEntry } from "./lib/audit";
import { router } from "./router";

vi.mock("./context/ConfigContext", () => ({ useConfig: () => ({ ui: { appName: "Test App", defaultTheme: "auto" }, version: "1", startedAtMs: 0 }) }));
vi.mock("./context/ThemeContext", () => ({ useTheme: () => ({ mode: "light", setMode: vi.fn() }) }));
const admin: User = { id: "admin", name: "Admin", email: "admin@example.com", role: "admin", active: true, createdAt: "2026-01-01", updatedAt: "2026-01-01" };
const adminParty = { kind: "user", id: "admin", name: "admin@example.com" };
const entries: AuditEntry[] = [
  { id: "4", at: "2026-12-01T10:03:00Z", action: "user.delete", result: "success", actor: adminParty, target: { kind: "user", id: "gone", name: "gone@example.com" } },
  { id: "3", at: "2026-12-01T10:02:00Z", action: "client.update", result: "success", actor: adminParty, target: { kind: "client", id: "shop", name: "Shop" }, detail: "changed: client_name", address: "192.0.2.7", requestId: "req-3", sessionId: "browser" },
  { id: "2", at: "2026-12-01T10:01:00Z", action: "user.sign_in", result: "failure", actor: { kind: "user", name: "Unknown account" }, target: { kind: "user", name: "Unknown account" } },
  { id: "0", at: "2026-12-01T10:00:30Z", action: "client.create", result: "success", actor: { kind: "registration_token", id: "invitation", name: "Partner" }, target: { kind: "client", id: "notes", name: "Fieldnotes" } },
  { id: "1", at: "2026-12-01T10:00:00Z", action: "future.action", result: "success", actor: { kind: "system", name: "Server" }, target: { kind: "signing_key", id: "key-1" } },
];
const noFilters = { q: "", action: "", result: "", from: "", to: "" };
function setup(user = admin, search = "") {
  vi.spyOn(api, "session").mockResolvedValue({ user, csrfToken: "csrf", expiresAt: new Date(Date.now() + 3600000).toISOString() });
  const testRouter = createRouter({ routeTree: router.routeTree, history: createMemoryHistory({ initialEntries: ["/audit" + search] }) });
  render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}><ToastProvider><AuthProvider><RouterProvider router={testRouter} /></AuthProvider></ToastProvider></QueryClientProvider>);
  return testRouter;
}
beforeEach(() => {
  vi.spyOn(api, "auditLog").mockImplementation(async (_filters, page) => ({ entries, total: 30, page, pageSize: 25, retentionHours: 8760 }));
});

describe("audit log", () => {
  it("is hidden from regular users", async () => {
    setup({ ...admin, role: "user" });
    expect(await screen.findByRole("heading", { name: "Access denied" })).toBeInTheDocument();
    expect(screen.queryByRole("link", { name: "Audit log" })).not.toBeInTheDocument();
    expect(api.auditLog).not.toHaveBeenCalled();
  });
  it("shows events, and links only to records that can still exist", async () => {
    setup();
    const [, deleted, changed, failed, registered, unknown] = await screen.findAllByRole("row");
    expect(screen.getByRole("link", { name: "Audit log" })).toBeInTheDocument();
    expect(screen.getByText(/Entries are deleted after 365 days/)).toBeInTheDocument();
    expect(within(deleted).getByText("gone@example.com")).not.toHaveAttribute("href");
    expect(within(changed).getByRole("link", { name: "Shop" })).toHaveAttribute("href", "/clients/shop");
    expect(within(changed).getByText("192.0.2.7")).toBeInTheDocument();
    expect(within(changed).getByText("changed: client_name")).toBeInTheDocument();
    expect(within(changed).getByRole("link", { name: "View session" })).toHaveAttribute("href", "/activity/sessions?q=browser");
    expect(within(deleted).queryByRole("link", { name: "View session" })).not.toBeInTheDocument();
    expect(within(failed).getByText("failed")).toBeInTheDocument();
    expect(within(failed).getByText("Same as actor")).toBeInTheDocument();
    expect(within(registered).getByRole("link", { name: "Partner" })).toHaveAttribute("href", "/clients/initial-access-tokens?q=invitation");
    expect(within(unknown).getByText("future.action")).toBeInTheDocument();
    expect(within(unknown).getByText("key-1")).toBeInTheDocument();
  });
  it("applies filters on submission and keeps them while paging and exporting", async () => {
    setup();
    await userEvent.type(await screen.findByLabelText("Search audit log"), "alice");
    await userEvent.selectOptions(screen.getByLabelText("Action"), "Sign-in");
    await userEvent.selectOptions(screen.getByLabelText("Result"), "Failed");
    expect(api.auditLog).toHaveBeenCalledTimes(1);
    await userEvent.click(screen.getByRole("button", { name: "Search" }));
    const filters = { ...noFilters, q: "alice", action: "user.sign_in", result: "failure" };
    await waitFor(() => expect(api.auditLog).toHaveBeenLastCalledWith(expect.objectContaining(filters), 1, expect.any(AbortSignal)));
    await waitFor(() => expect(screen.getByRole("button", { name: "Next" })).toBeEnabled());
    await userEvent.type(screen.getByLabelText("Search audit log"), " unsubmitted");
    await userEvent.click(screen.getByRole("button", { name: "Next" }));
    await waitFor(() => expect(api.auditLog).toHaveBeenLastCalledWith(expect.objectContaining(filters), 2, expect.any(AbortSignal)));
    const exportLog = vi.spyOn(api, "exportAuditLog").mockRejectedValue(new ApiError("VALIDATION", 400, "Choose a shorter period."));
    await userEvent.click(screen.getByRole("button", { name: "Export CSV" }));
    expect(exportLog).toHaveBeenCalledWith(expect.objectContaining(filters), "csv");
    expect(await screen.findByText("Choose a shorter period.")).toBeInTheDocument();
  });
  it("takes its filters from the address, to the minute when it says so", async () => {
    const from = "2026-12-30T13:00:00Z";
    const { history } = setup(admin, `?action=user.sign_in&result=failure&from=${from}&to=tomorrow`);
    await waitFor(() => expect(api.auditLog).toHaveBeenLastCalledWith({ ...noFilters, action: "user.sign_in", result: "failure", from }, 1, expect.any(AbortSignal)));
    expect(await screen.findByLabelText("Action")).toHaveValue("user.sign_in");
    const field = screen.getByLabelText(/^From \d/); // it adds the time of day
    expect(field).toHaveValue(localDay(from));
    expect(auditParams({ ...noFilters, from }).get("from")).toBe("2026-12-30T13:00:00.000Z");
    fireEvent.change(field, { target: { value: "2026-12-29" } });
    expect(screen.getByLabelText("From")).toHaveValue("2026-12-29");
    await userEvent.click(screen.getByRole("button", { name: "Search" }));
    await waitFor(() => expect(history.location.search).toBe("?action=user.sign_in&result=failure&from=2026-12-29"));
  });
  it("says that nothing matches outside the table, which is wider than a phone", async () => {
    vi.mocked(api.auditLog).mockResolvedValue({ entries: [], total: 0, page: 1, pageSize: 25, retentionHours: 8760 });
    setup(admin, "?q=gone");
    expect(await screen.findByText("No audit entries match.")).toBeInTheDocument();
    expect(screen.queryByRole("table")).not.toBeInTheDocument();
  });
  it("includes the whole of both chosen days", () => {
    const params = auditParams({ ...noFilters, from: "2026-12-30", to: "2026-12-31" });
    expect(params.get("from")).toBe(new Date(2026, 11, 30).toISOString());
    expect(params.get("to")).toBe(new Date(2027, 0, 1).toISOString());
    expect([...auditParams(noFilters).keys()]).toEqual([]);
  });
  it("describes retention", () => {
    expect(retentionText(0)).toBe("Entries are kept forever.");
    expect(retentionText(24)).toBe("Entries are deleted after 1 day.");
  });
});
