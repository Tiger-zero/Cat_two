import { create, toBinary } from "@bufbuild/protobuf";
import { timestampFromDate } from "@bufbuild/protobuf/wkt";
import { Code } from "@connectrpc/connect";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { RefreshTokenResponseSchema } from "@/types/proto/api/auth_service_pb";
import { redirectOnAuthFailure } from "@/utils/auth-redirect";

vi.mock("@/utils/auth-redirect", () => ({ redirectOnAuthFailure: vi.fn() }));

const refreshPath = "/memos.api.AuthService/RefreshToken";
const testTokenExpiry = () => new Date(Date.now() + 600_000);

async function openTab() {
  vi.resetModules();
  const auth = await import("@/auth-state");
  const connect = await import("@/connect");
  return { ...auth, ...connect };
}

function refreshResponse(token: string) {
  const message = create(RefreshTokenResponseSchema, {
    accessToken: token,
    accessTokenExpireTime: timestampFromDate(testTokenExpiry()),
  });
  return new Response(toBinary(RefreshTokenResponseSchema, message) as Uint8Array<ArrayBuffer>, {
    headers: { "content-type": "application/proto" },
  });
}

function unauthorizedRefresh() {
  return Response.json({ code: "unauthenticated", message: "refresh revoked" }, { status: 401 });
}

function browserToken(sessionID: string, revision = 1) {
  return `test.${btoa(JSON.stringify({ sid: sessionID, revision })).replace(/=+$/u, "")}.token`;
}

function enableBroadcast() {
  const peers = new Set<Peer>();
  class Peer {
    onmessage?: (event: { data: unknown }) => void;
    constructor() {
      peers.add(this);
    }
    postMessage(data: unknown) {
      for (const peer of peers) {
        if (peer !== this) peer.onmessage?.({ data });
      }
    }
  }
  vi.stubGlobal("BroadcastChannel", Peer);
}

describe("rotation of the refresh cookie shared by tabs", () => {
  beforeEach(() => {
    localStorage.clear();
    vi.stubGlobal("BroadcastChannel", undefined);
    vi.stubGlobal("navigator", { locks: undefined });
  });

  afterEach(() => {
    vi.unstubAllGlobals();
    localStorage.clear();
  });

  it("serializes cookie rotation even when tabs cannot broadcast tokens", async () => {
    let pending = Promise.resolve();
    const request = vi.fn((_name: string, task: () => Promise<void>) => {
      const next = pending.then(task);
      pending = next.catch(() => {});
      return next;
    });
    vi.stubGlobal("navigator", { locks: { request } });
    const fetch = vi.fn(async () => refreshResponse("new-access-token"));
    vi.stubGlobal("fetch", fetch);
    const first = await openTab();
    first.setAccessToken("old-access-token", testTokenExpiry());
    const second = await openTab();
    expect(second.getAccessToken()).toBeNull();

    await Promise.all([first.refreshAccessToken(), second.refreshAccessToken()]);

    expect(request).toHaveBeenCalledTimes(2);
    expect(fetch).toHaveBeenCalledTimes(2);
    expect(first.getAccessToken()).toBe("new-access-token");
    expect(second.getAccessToken()).toBe("new-access-token");
  });

  it("retries an authenticated fetch with the shared token when it was published before the response arrived", async () => {
    enableBroadcast();
    const first = await openTab();
    const second = await openTab();
    const oldToken = browserToken("shared");
    const newToken = browserToken("shared", 2);
    first.setAccessToken(oldToken, testTokenExpiry());
    // The new tab must establish its own session before it can receive refreshes.
    expect(second.getAccessToken()).toBeNull();
    second.setAccessToken(oldToken, testTokenExpiry());
    const fetch = vi.fn(async (input: URL, init: RequestInit) => {
      expect(input.pathname).toBe("/internal/trash");
      const authorization = new Headers(init.headers).get("Authorization");
      if (authorization === `Bearer ${oldToken}`) {
        first.setAccessToken(newToken, testTokenExpiry());
        return new Response(null, { status: 401 });
      }
      expect(authorization).toBe(`Bearer ${newToken}`);
      return Response.json({ memos: [] });
    });
    vi.stubGlobal("fetch", fetch);

    expect(await second.authenticatedFetch("/internal/trash")).toMatchObject({ status: 200 });
    expect(fetch).toHaveBeenCalledTimes(2);
    expect(redirectOnAuthFailure).not.toHaveBeenCalled();
  });

  it("recovers the winning token from a peer broadcast after a conflicting refresh on LAN HTTP", async () => {
    enableBroadcast();
    const first = await openTab();
    const second = await openTab();
    const oldToken = browserToken("shared");
    const newToken = browserToken("shared", 2);
    first.setAccessToken(oldToken, testTokenExpiry());
    // The new tab must establish its own session before it can receive refreshes.
    expect(second.getAccessToken()).toBeNull();
    second.setAccessToken(oldToken, testTokenExpiry());
    const fetch = vi.fn(async (input: string) => {
      expect(new URL(input).pathname).toBe(refreshPath);
      first.setAccessToken(newToken, testTokenExpiry());
      return unauthorizedRefresh();
    });
    vi.stubGlobal("fetch", fetch);

    await second.refreshAccessToken();

    expect(fetch).toHaveBeenCalledTimes(1);
    expect(second.getAccessToken()).toBe(newToken);
  });

  it("discards previously persisted access tokens and resumes through the HttpOnly cookie after reload", async () => {
    localStorage.setItem("memos_access_token", browserToken("legacy"));
    localStorage.setItem("memos_token_expires_at", testTokenExpiry().toISOString());
    const tab = await openTab();
    expect(tab.getAccessToken()).toBeNull();
    const token = browserToken("current");
    const fetch = vi.fn(async (input: string, init: RequestInit) => {
      expect(new URL(input).pathname).toBe(refreshPath);
      expect(init.credentials).toBe("include");
      expect(new Headers(init.headers).get("Authorization")).toBeNull();
      return refreshResponse(token);
    });
    vi.stubGlobal("fetch", fetch);
    await tab.refreshAccessToken();
    expect(tab.getAccessToken()).toBe(token);
    expect(localStorage.getItem("memos_access_token")).toBeNull();
    expect(localStorage.getItem("memos_token_expires_at")).toBeNull();
    expect(sessionStorage.getItem("memos_access_token")).toBeNull();
  });

  it("recovers a rotated cookie without Web Locks or BroadcastChannel", async () => {
    const tab = await openTab();
    const oldToken = browserToken("lan");
    const newToken = browserToken("lan", 2);
    tab.setAccessToken(oldToken, testTokenExpiry());
    const fetch = vi
      .fn()
      .mockResolvedValueOnce(Response.json({ code: "unauthenticated", message: "refresh token revoked" }, { status: 401 }))
      .mockResolvedValueOnce(refreshResponse(newToken));
    vi.stubGlobal("fetch", fetch);
    await tab.refreshAccessToken();
    expect(tab.getAccessToken()).toBe(newToken);
    expect(fetch).toHaveBeenCalledTimes(2);
  });

  it("propagates a rejected refresh when the session cannot be recovered", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn(async () => unauthorizedRefresh()),
    );
    const tab = await openTab();
    tab.setAccessToken("old-access-token", testTokenExpiry());

    await expect(tab.refreshAccessToken()).rejects.toMatchObject({ code: Code.Unauthenticated });
  });

  it("uses the existing cookie once when upgrading an unbound access token", async () => {
    const tab = await openTab();
    tab.setAccessToken("legacy-access-token", testTokenExpiry());
    const upgraded = browserToken("migrated-session");
    const fetch = vi.fn(async (input: URL | string, init: RequestInit) => {
      const headers = new Headers(init.headers);
      if (new URL(input).pathname === refreshPath) {
        expect(headers.get("x-memos-session-id")).toBeNull();
        return refreshResponse(upgraded);
      }
      if (headers.get("Authorization") === "Bearer legacy-access-token") return unauthorizedRefresh();
      expect(headers.get("Authorization")).toBe(`Bearer ${upgraded}`);
      return Response.json({ memos: [] });
    });
    vi.stubGlobal("fetch", fetch);

    await expect(tab.authenticatedFetch("/internal/trash")).resolves.toMatchObject({ status: 200 });
    expect(tab.getAccessToken()).toBe(upgraded);
    expect(fetch).toHaveBeenCalledTimes(3);
  });

  it("ends the same session in another tab and preserves a different session", async () => {
    const first = await openTab();
    const originalToken = browserToken("sign-out-target");
    const otherToken = browserToken("other-session");
    first.setAccessToken(originalToken, testTokenExpiry());
    const peer = await openTab();
    peer.setAccessToken(originalToken, testTokenExpiry());
    const peerEnded = vi.fn();
    const unsubscribePeer = peer.onAccessSessionEnd(peerEnded);
    const other = await openTab();
    other.setAccessToken(otherToken, testTokenExpiry());
    const otherEnded = vi.fn();
    const unsubscribeOther = other.onAccessSessionEnd(otherEnded);

    first.endAccessSession(originalToken);
    window.dispatchEvent(new StorageEvent("storage", { key: "memos_signed_out_session", newValue: "sign-out-target" }));

    expect(peerEnded).toHaveBeenCalledOnce();
    expect(peer.getAccessToken()).toBeNull();
    expect(otherEnded).not.toHaveBeenCalled();
    expect(other.getAccessToken()).toBe(otherToken);
    expect(localStorage.getItem("memos_access_token")).toBeNull();
    unsubscribePeer();
    unsubscribeOther();
  });

  it("keeps a tab signed out if its in-flight refresh finishes after logout", async () => {
    const tab = await openTab();
    const originalToken = browserToken("interrupted-session");
    tab.setAccessToken(originalToken, testTokenExpiry());
    let completeRefresh!: (response: Response) => void;
    const fetch = vi.fn(async (_input: string, init: RequestInit) => {
      expect(new Headers(init.headers).get("x-memos-session-id")).toBe("interrupted-session");
      return new Promise<Response>((resolve) => {
        completeRefresh = resolve;
      });
    });
    vi.stubGlobal("fetch", fetch);

    const pending = tab.refreshAccessToken();
    await vi.waitFor(() => expect(fetch).toHaveBeenCalledOnce());
    tab.endAccessSession(originalToken);
    completeRefresh(refreshResponse(browserToken("interrupted-session", 2)));

    await expect(pending).rejects.toMatchObject({ code: Code.Unauthenticated });
    expect(tab.getAccessToken()).toBeNull();
    expect(localStorage.getItem("memos_access_token")).toBeNull();
  });
});
