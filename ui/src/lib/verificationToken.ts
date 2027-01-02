// Keeps the token of a verification link while its user signs in. It must not
// be in the sign-in page's address, where it could reach server logs. This
// storage belongs to one tab, and the token works only once and for its own
// account. It stays after use, so that the page can show the result again.
const key = "email-verification-token";

export function keepToken(token: string) {
  try { window.sessionStorage.setItem(key, token); }
  catch { /* storage is blocked: opening the link again after signing in still works */ }
}
export function keptToken(): string {
  try { return window.sessionStorage.getItem(key) ?? ""; }
  catch { return ""; }
}
export function dropToken() {
  try { window.sessionStorage.removeItem(key); }
  catch { /* nothing was kept */ }
}
