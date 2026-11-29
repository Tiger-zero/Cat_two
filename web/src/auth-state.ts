import { AUTH_REASON_IDLE_SESSION } from "@/utils/redirect-safety";

// A reload starts without a bearer token and resumes through the HttpOnly cookie.
let accessToken: string | null = null;
let tokenExpiresAt: Date | null = null;
let signedOutInThisTab = false;

// Discard credentials persisted by earlier versions without reading them.
try {
  localStorage.removeItem("memos_access_token");
  localStorage.removeItem("memos_token_expires_at");
} catch {
  // Storage may be unavailable in private browsing.
}
const SIGNED_OUT_SESSION_KEY = "memos_signed_out_session";
const IDLE_SIGNED_OUT_SESSION_KEY = "memos_idle_signed_out_session";

// BroadcastChannel lets tabs share freshly-refreshed tokens so that only one
// tab needs to hit the refresh endpoint. When another tab successfully refreshes
// we adopt the new token immediately, avoiding a redundant (and potentially
// conflicting) refresh request of our own.
const TOKEN_CHANNEL_NAME = "memos_token_sync";

// Token refresh policy:
// - REQUEST_TOKEN_EXPIRY_BUFFER_MS: used for normal API requests.
// - FOCUS_TOKEN_EXPIRY_BUFFER_MS: used on tab visibility restore to refresh earlier.
export const REQUEST_TOKEN_EXPIRY_BUFFER_MS = 30 * 1000;
export const FOCUS_TOKEN_EXPIRY_BUFFER_MS = 2 * 60 * 1000;

export type AccessSessionEndReason = typeof AUTH_REASON_IDLE_SESSION;
type TokenBroadcastMessage = { token: string; expiresAt: string } | { signedOutSession: string; reason?: AccessSessionEndReason };

const signedOutSessions = new Set<string>();
const sessionEndListeners = new Set<(reason?: AccessSessionEndReason) => void>();
const tokenChangeListeners = new Set<() => void>();

function notifyTokenChange(): void {
  for (const listener of tokenChangeListeners) listener();
}

export function onAccessTokenChange(listener: () => void): () => void {
  tokenChangeListeners.add(listener);
  return () => tokenChangeListeners.delete(listener);
}

export function accessSessionID(token: string | null): string {
  const encoded = token?.split(".")[1];
  if (!encoded) return "";
  try {
    const claims = JSON.parse(atob(encoded.replace(/-/g, "+").replace(/_/g, "/"))) as { sid?: unknown } | null;
    return typeof claims?.sid === "string" ? claims.sid : "";
  } catch {
    return "";
  }
}

function isSameAccessSession(left: string | null, right: string | null): boolean {
  const session = accessSessionID(left);
  return left === right || (session !== "" && session === accessSessionID(right));
}

function canAdoptAccessToken(token: string): boolean {
  const currentSession = accessSessionID(accessToken);
  const nextSession = accessSessionID(token);
  // Only a tab which has authenticated this session may adopt its refresh.
  return currentSession !== "" && !signedOutInThisTab && !hasEnded(nextSession) && currentSession === nextSession;
}

function hasEnded(sessionID: string): boolean {
  if (!sessionID) return false;
  if (signedOutSessions.has(sessionID)) return true;
  try {
    return localStorage.getItem(SIGNED_OUT_SESSION_KEY) === sessionID;
  } catch {
    return false;
  }
}

function applySessionEnd(sessionID: string, reason?: AccessSessionEndReason): void {
  if (!sessionID) return;
  signedOutSessions.add(sessionID);
  if (accessSessionID(accessToken) === sessionID) {
    signedOutInThisTab = true;
    accessToken = null;
    tokenExpiresAt = null;
    for (const listener of sessionEndListeners) listener(reason);
    notifyTokenChange();
  }
}

let tokenChannel: BroadcastChannel | null = null;

function getTokenChannel(): BroadcastChannel | null {
  if (tokenChannel) return tokenChannel;
  try {
    tokenChannel = new BroadcastChannel(TOKEN_CHANNEL_NAME);
    tokenChannel.onmessage = (event: MessageEvent<TokenBroadcastMessage>) => {
      const message = event.data;
      if (!message) return;
      if ("signedOutSession" in message) {
        applySessionEnd(message.signedOutSession, message.reason);
        return;
      }
      const { token, expiresAt } = message;
      const expiry = new Date(expiresAt);
      if (token && expiry.getTime() > Date.now() && canAdoptAccessToken(token)) {
        // Another tab refreshed — adopt the token in-memory so we don't
        // fire our own refresh request.
        accessToken = token;
        tokenExpiresAt = expiry;
        notifyTokenChange();
      }
    };
  } catch {
    // BroadcastChannel not available (e.g. some privacy modes)
    tokenChannel = null;
  }
  return tokenChannel;
}

function broadcast(message: TokenBroadcastMessage): void {
  try {
    getTokenChannel()?.postMessage(message);
  } catch {
    // The browser may disable cross-tab messaging. Each tab can refresh its cookie.
  }
}

// Initialize the channel at module load so the listener is registered
// before any token refresh can occur in any tab.
getTokenChannel();
window.addEventListener("storage", (event) => {
  if (event.key === SIGNED_OUT_SESSION_KEY && event.newValue) {
    let reason: AccessSessionEndReason | undefined;
    try {
      if (localStorage.getItem(IDLE_SIGNED_OUT_SESSION_KEY) === event.newValue) reason = AUTH_REASON_IDLE_SESSION;
    } catch {
      // BroadcastChannel also carries the reason when storage access fails.
    }
    applySessionEnd(event.newValue, reason);
  }
});

/** Subscribe to sign-out in other same-origin tabs for this session. */
export function onAccessSessionEnd(listener: (reason?: AccessSessionEndReason) => void): () => void {
  sessionEndListeners.add(listener);
  return () => sessionEndListeners.delete(listener);
}

export const getAccessToken = (): string | null => accessToken;

// A peer tab may have refreshed the cookie and broadcast its new token while
// this tab was waiting for the refresh lock or handling a 401.
export function hasRefreshedAccessToken(previousToken: string | null): boolean {
  const previousSession = accessSessionID(previousToken);
  return (
    accessToken !== null &&
    accessToken !== previousToken &&
    (!previousSession || previousSession === accessSessionID(accessToken)) &&
    !isTokenExpired(0)
  );
}

export const setAccessToken = (token: string | null, expiresAt?: Date): void => {
  if (token && hasEnded(accessSessionID(token))) return;
  if (token) signedOutInThisTab = false;
  accessToken = token;
  tokenExpiresAt = expiresAt || null;

  if (token && expiresAt) {
    broadcast({ token, expiresAt: expiresAt.toISOString() });
  }
  notifyTokenChange();
};

export const isTokenExpired = (bufferMs: number = REQUEST_TOKEN_EXPIRY_BUFFER_MS): boolean => {
  if (!tokenExpiresAt) return true;
  // Consider expired with a safety buffer before actual expiry.
  return new Date() >= new Date(tokenExpiresAt.getTime() - bufferMs);
};

export const clearAccessToken = (): void => {
  accessToken = null;
  tokenExpiresAt = null;
  notifyTokenChange();
};

// A signed-out tab needs an explicit sign-in before it may refresh again.
export const mayRefreshAccessSession = (): boolean => !signedOutInThisTab;

/** Clear a confirmed logout without disturbing a newer or different session. */
export function endAccessSession(token: string | null, reason?: AccessSessionEndReason): void {
  const sessionID = accessSessionID(token);
  if (!sessionID) {
    if (isSameAccessSession(token, accessToken)) {
      clearAccessToken();
      signedOutInThisTab = true;
      for (const listener of sessionEndListeners) listener(reason);
    }
    return;
  }
  applySessionEnd(sessionID, reason);
  broadcast({ signedOutSession: sessionID, ...(reason ? { reason } : {}) });
  try {
    if (reason === AUTH_REASON_IDLE_SESSION) localStorage.setItem(IDLE_SIGNED_OUT_SESSION_KEY, sessionID);
    localStorage.setItem(SIGNED_OUT_SESSION_KEY, sessionID);
  } catch {
    // BroadcastChannel still delivers the same logout when storage is disabled.
  }
}
