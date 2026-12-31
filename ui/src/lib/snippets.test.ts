import { expect, it } from "vitest";
import { snippets } from "./snippets";

const signIn = { grant_types: ["authorization_code"], redirect_uris: ["https://app.example/cb"] };
const code = (client: Parameters<typeof snippets>[1], id = "app") => snippets(id, client, "https://id.example", "https://id.example/token").map((snippet) => snippet.code).join("\n");

it("uses the client's own authentication method", () => {
  expect(code({ ...signIn, token_endpoint_auth_method: "client_secret_basic" })).toContain("client.ClientSecretBasic(");
  expect(code({ ...signIn, token_endpoint_auth_method: "client_secret_post" })).toContain("client.ClientSecretPost(");
  const browser = code({ ...signIn, token_endpoint_auth_method: "none" });
  expect(browser).toContain("client.None()");
  expect(browser).not.toContain("CLIENT_SECRET");
});
it("shows a token request for services, and nothing for methods it does not cover", () => {
  expect(code({ grant_types: ["client_credentials"] })).toBe(`curl 'https://id.example/token' \\\n  -u 'app:'"$CLIENT_SECRET" \\\n  -d grant_type=client_credentials \\\n  -d resource=https://api.example.com`);
  expect(code({ ...signIn, token_endpoint_auth_method: "private_key_jwt" })).toBe("");
});
it("keeps registered values inside their quotes", () => {
  expect(code({ grant_types: ["client_credentials"] }, "a'; rm b")).toContain(`'a'\\''; rm b:'`);
  expect(code({ ...signIn, redirect_uris: ['https://a.example/"+x'] })).toContain('"https://a.example/\\"+x"');
});
