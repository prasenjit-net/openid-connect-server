import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { ToastProvider } from "./context/ToastContext";
import { api, ApiError } from "./lib/api";
import { metadataLabel } from "./lib/metadata";
import ServerMetadataPage from "./pages/ServerMetadata";

const issuer = "https://id.example.com";
const discovery = {
  issuer, authorization_endpoint: `${issuer}/authorize`, jwks_uri: `${issuer}/jwks`,
  scopes_supported: ["openid", "profile"], claims_parameter_supported: false, backchannel_logout_supported: true,
};
const key = { kty: "RSA", kid: "key-1", alg: "RS256", use: "sig", n: "abc", e: "AQAB" };

function setup() {
  const user = userEvent.setup(); // installs a readable clipboard stub
  render(<QueryClientProvider client={new QueryClient()}><ToastProvider><ServerMetadataPage /></ToastProvider></QueryClientProvider>);
  return user;
}

beforeEach(() => {
  vi.spyOn(api, "openidMetadata").mockResolvedValue(discovery);
  vi.spyOn(api, "oauthMetadata").mockResolvedValue({ issuer });
  vi.spyOn(api, "jwks").mockResolvedValue({ keys: [key] });
});

describe("server metadata page", () => {
  it("copies endpoints, lists, keys and whole documents", async () => {
    const user = setup();
    await user.click(await screen.findByRole("button", { name: "Copy Authorization endpoint" }));
    expect(await navigator.clipboard.readText()).toBe(`${issuer}/authorize`);
    expect(screen.getByText("Authorization endpoint copied")).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "Copy OpenID Connect discovery URL" }));
    expect(await navigator.clipboard.readText()).toBe(`${issuer}/.well-known/openid-configuration`);
    await user.click(screen.getByRole("button", { name: "Copy Scopes supported" }));
    expect(await navigator.clipboard.readText()).toBe('["openid","profile"]');
    await user.click(await screen.findByRole("button", { name: "Copy public key key-1" }));
    expect(JSON.parse(await navigator.clipboard.readText())).toEqual(key);
    await user.click(screen.getByRole("button", { name: "Copy OpenID Connect discovery JSON" }));
    expect(JSON.parse(await navigator.clipboard.readText())).toEqual(discovery);
  });

  it("shows every discovery field, including ones the UI does not know", async () => {
    vi.mocked(api.openidMetadata).mockResolvedValue({ ...discovery, future_limit: 5 });
    setup();
    for (const field of [...Object.keys(discovery), "future_limit"]) expect(await screen.findByText(field)).toBeInTheDocument();
    const features = within(screen.getByRole("region", { name: "Features" }));
    expect(features.getByText("Yes")).toBeInTheDocument();
    expect(features.getByText("No")).toBeInTheDocument();
  });

  it("reports a failed copy", async () => {
    const user = setup();
    vi.spyOn(navigator.clipboard, "writeText").mockRejectedValue(new Error("denied"));
    await user.click(await screen.findByRole("button", { name: "Copy Issuer" }));
    expect(await screen.findByText(/Unable to copy/)).toBeInTheDocument();
    expect(screen.queryByText("Issuer copied")).not.toBeInTheDocument();
  });

  it("explains when OpenID Connect is disabled", async () => {
    vi.mocked(api.openidMetadata).mockRejectedValue(new ApiError("HTTP_404", 404, "Not Found"));
    setup();
    expect(await screen.findByRole("heading", { name: "OpenID Connect is disabled" })).toBeInTheDocument();
  });

  it("keeps the page usable when only the keys fail to load", async () => {
    vi.mocked(api.jwks).mockRejectedValue(new ApiError("NETWORK", 0, "Cannot reach the server"));
    setup();
    expect(await screen.findByText(/Unable to load signing keys/)).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Copy Issuer" })).toBeInTheDocument();
  });

  it("turns field names into readable labels", () => {
    expect(metadataLabel("jwks_uri")).toBe("JWKS URI");
    expect(metadataLabel("id_token_signing_alg_values_supported")).toBe("ID token signing algorithm values supported");
  });
});
