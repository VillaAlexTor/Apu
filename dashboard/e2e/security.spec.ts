import { test, expect } from "@playwright/test";
import { csrfFromCookies, sessionHeader } from "../src/lib/auth-cookies";

test("las solicitudes del servidor reenvían únicamente la sesión de APU", () => {
  const local = "a".repeat(43);
  const secure = "b".repeat(43);
  const jar = new Map([
    ["tracking", { value: "unrelated" }],
    ["apu_session", { value: local }],
    ["apu_csrf", { value: local }],
  ]);
  expect(sessionHeader(jar)).toBe("apu_session=" + local);
  jar.set("__Host-apu_session", { value: secure });
  expect(sessionHeader(jar)).toBe("__Host-apu_session=" + secure);
  jar.set("__Host-apu_session", { value: secure + "; extra=value" });
  expect(sessionHeader(jar)).toBeUndefined();
  expect(sessionHeader(new Map())).toBeUndefined();
  expect(csrfFromCookies("apu_csrf=" + local + "; __Host-apu_csrf=" + secure)).toBe(secure);
  expect(csrfFromCookies("apu_csrf=" + local + "; __Host-apu_csrf=%")).toBe("");
  expect(csrfFromCookies("apu_csrf=" + local + "; apu_csrf=" + secure)).toBe("");
  expect(csrfFromCookies("apu_csrf=" + local)).toBe(local);
});

test("el panel impide marcos externos y limita los datos del navegador", async ({ request }) => {
  for (const path of ["/", "/activar", "/restablecer", "/mfa"]) {
    const response = await request.get(path);
    expect(response.ok()).toBeTruthy();
    const headers = response.headers();
    expect(headers["x-powered-by"]).toBeUndefined();
    expect(headers["x-content-type-options"]).toBe("nosniff");
    expect(headers["referrer-policy"]).toBe("no-referrer");
    expect(headers["x-frame-options"]).toBe("DENY");
    expect(headers["content-security-policy"]).toContain("frame-ancestors 'none'");
    expect(headers["permissions-policy"]).toContain("geolocation=()");
  }
});
