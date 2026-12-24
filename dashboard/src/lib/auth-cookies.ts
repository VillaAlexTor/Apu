// The API issues 32 random bytes encoded as unpadded base64url. Never
// interpolate arbitrary browser cookie values into an upstream header.
const tokenFormat = /^[A-Za-z0-9_-]{43}$/;

type CookieSource = { get(name: string): { value: string } | undefined };

export function sessionHeader(source: CookieSource): string | undefined {
  const secure = source.get("__Host-apu_session");
  const cookie = secure ?? source.get("apu_session");
  if (!cookie || !tokenFormat.test(cookie.value)) return undefined;
  return (secure ? "__Host-apu_session=" : "apu_session=") + cookie.value;
}

export function csrfFromCookies(header: string): string {
  const cookies = header.split(/;\s*/);
  for (const prefix of ["__Host-apu_csrf=", "apu_csrf="]) {
    const matches = cookies.filter((item) => item.startsWith(prefix));
    if (matches.length === 0) continue;
    const token = matches[0].slice(prefix.length);
    return matches.length === 1 && tokenFormat.test(token) ? token : "";
  }
  return "";
}
