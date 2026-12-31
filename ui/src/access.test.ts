import { describe, expect, it } from "vitest";
import { accessEnds, accessSummary } from "./lib/access";
import type { Access, ActivityRecord } from "./lib/activity";

const record: ActivityRecord = { id: "r1", kind: "consents", status: "active", clientId: "portal", clientName: "Portal", scopes: ["openid"], createdAt: null, expiresAt: null, canRevoke: true };
const nothing: Access = { id: "a1", clientId: "portal", clientName: "Portal", userId: "alice", active: false, lastAt: null, sessions: 0, refresh: [], tokens: 0 };
const session = { id: "s1", startedAt: "2026-12-01T08:00:00Z", expiresAt: "2026-12-01T16:00:00Z" };
const refresh = [{ ...record, absoluteExpiry: "2026-12-31T08:00:00Z" }];

describe("access in words", () => {
  it.each([
    ["no access", {}],
    ["approved only", { approval: record }],
    ["no access", { approval: { ...record, status: "expired" as const } }],
    ["access token only", { tokens: 1, approval: record }],
    ["signed in", { sessions: 1, tokens: 1 }],
    ["offline access", { refresh }],
    ["signed in and offline access", { sessions: 1, refresh }],
    ["1 live token", { audience: "https://api.example.test", tokens: 1 }],
    ["no live tokens", { audience: "https://api.example.test" }],
  ])("%s", (summary, access: Partial<Access>) => expect(accessSummary({ ...nothing, ...access })).toBe(summary));

  it("ends with whatever lasts longest", () => {
    const access: Access = { ...nothing, sessions: 1, session, refresh, token: { ...record, expiresAt: "2026-12-01T08:10:00Z" } };
    expect(accessEnds(access, true)).toBe(refresh[0].absoluteExpiry);
    expect(accessEnds(access, false)).toBe(session.expiresAt); // refresh tokens are turned off
    expect(accessEnds({ ...access, sessions: 0, refresh: [] }, true)).toBe("2026-12-01T08:10:00Z"); // the session has ended
    expect(accessEnds(nothing, true)).toBeUndefined();
  });
});
