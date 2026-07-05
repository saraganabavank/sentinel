// Decodes a JWT's payload without verifying its signature — verification is
// the server's job (every request re-validates against the same signer);
// this is purely for the UI to read display claims (subject/tenant/roles)
// and check exp client-side to avoid sending a request we already know will
// 401, mirroring internal/auth.Manager.ValidateJWT's own Claims shape
// (sub/tenant/roles/exp).
window.Sentinel = window.Sentinel || {};

window.Sentinel.jwt = {
  decode(token) {
    if (!token || typeof token !== "string") return null;
    const parts = token.split(".");
    if (parts.length !== 3) return null;
    try {
      const payload = parts[1].replace(/-/g, "+").replace(/_/g, "/");
      const padded = payload + "=".repeat((4 - (payload.length % 4)) % 4);
      const json = decodeURIComponent(
        atob(padded)
          .split("")
          .map((c) => "%" + c.charCodeAt(0).toString(16).padStart(2, "0"))
          .join("")
      );
      return JSON.parse(json);
    } catch (err) {
      return null;
    }
  },

  isExpired(token) {
    const claims = window.Sentinel.jwt.decode(token);
    if (!claims || !claims.exp) return true;
    return Date.now() >= claims.exp * 1000;
  },
};
