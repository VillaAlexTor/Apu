const API_BASE_URL = process.env.NEXT_PUBLIC_API_BASE_URL ?? "http://localhost:8081/api/v1";

type APIErrorBody = { error?: { code?: string; message?: string } };

export type Membership = {
  tenantId: string;
  tenantName: string;
  role: "tenant_owner" | "tenant_admin" | "guardian";
};

export type Family = {
  id: string;
  tenantId: string;
  name: string;
  createdAt: string;
  updatedAt: string;
};

export type Guardian = {
  userId: string;
  displayName: string;
  active: boolean;
};

export type AuthenticatedUser = {
  id: string;
  email: string;
  displayName: string;
  platformRole?: "platform_admin" | "support_agent";
  memberships: Membership[];
};

export type SessionResult = {
  expiresAt: string;
  user: AuthenticatedUser;
  redirect: "/platform" | "/admin" | "/familia" | "/acceso-pendiente";
};

export type LoginSuccess = SessionResult & { csrfToken: string; recoveryCodes?: string[] };
export type MFAChallengeResult = { mfaRequired: true; mode: "enroll" | "verify"; challenge: string };
export type LoginResult = LoginSuccess | MFAChallengeResult;

export type PlatformSummary = {
  tenantsTotal: number;
  tenantsActive: number;
  usersActive: number;
  usersInvited: number;
  usersSuspended: number;
  pendingInvitations: number;
};

export type TenantRecord = {
  id: string;
  slug: string;
  name: string;
  status: "active" | "suspended" | "deactivated";
  ownerName?: string;
  ownerEmail?: string;
  userCount: number;
  activeSessions: number;
  createdAt: string;
};

export type PendingInvitation = Membership & {
  id: string;
  expiresAt: string;
};

export type PlatformUser = {
  id: string;
  email: string;
  displayName: string;
  status: "invited" | "active" | "suspended" | "deactivated";
  platformRole?: "platform_admin" | "support_agent";
  memberships: Membership[];
  pendingInvitation?: PendingInvitation;
  activeSessions: number;
  createdAt: string;
};

export type AuditEvent = {
  id: number;
  actorEmail?: string;
  tenantName?: string;
  action: string;
  resourceType: string;
  resourceId?: string;
  metadata: Record<string, unknown>;
  occurredAt: string;
};

export type PlatformSnapshot = {
  summary: PlatformSummary;
  tenants: TenantRecord[];
  users: PlatformUser[];
  audit: AuditEvent[];
};

export class APIError extends Error {
  constructor(message: string, readonly status: number, readonly code: string) {
    super(message);
  }
}

async function request<T>(path: string, init?: RequestInit): Promise<T> {
  const response = await fetch(`${API_BASE_URL}${path}`, {
    ...init,
    credentials: "include",
    headers: {
      ...(init?.body ? { "Content-Type": "application/json" } : {}),
      ...init?.headers,
    },
  });
  if (!response.ok) {
    const body = (await response.json().catch(() => ({}))) as APIErrorBody;
    throw new APIError(
      body.error?.message ?? "No pudimos completar la solicitud.",
      response.status,
      body.error?.code ?? "unknown_error",
    );
  }
  if (response.status === 204) return undefined as T;
  return (await response.json()) as T;
}

function csrfToken(): string {
  if (typeof document === "undefined") return "";
  const cookie = document.cookie
    .split("; ")
    .find((item) => item.startsWith("apu_csrf=") || item.startsWith("__Host-apu_csrf="));
  return cookie ? decodeURIComponent(cookie.slice(cookie.indexOf("=") + 1)) : "";
}

function mutation(method: "POST" | "PATCH" | "PUT" | "DELETE", body?: unknown, headers?: Record<string, string>): RequestInit {
  return {
    method,
    headers: { "X-CSRF-Token": csrfToken(), ...headers },
    ...(body === undefined ? {} : { body: JSON.stringify(body) }),
  };
}

export function login(email: string, password: string): Promise<LoginResult> {
  return request("/auth/login", { method: "POST", body: JSON.stringify({ email, password }) });
}

export function startMFAEnrollment(challenge: string): Promise<{ secret: string; provisioningUri: string }> {
  return request("/auth/mfa/enroll", { method: "POST", body: JSON.stringify({ challenge }) });
}

export function confirmMFAEnrollment(challenge: string, code: string): Promise<LoginSuccess> {
  return request("/auth/mfa/enroll/confirm", { method: "POST", body: JSON.stringify({ challenge, code }) });
}

export function verifyMFA(challenge: string, code: string): Promise<LoginSuccess> {
  return request("/auth/mfa/verify", { method: "POST", body: JSON.stringify({ challenge, code }) });
}

export function requestPasswordReset(email: string): Promise<{ status: string; developmentResetToken?: string }> {
  return request("/auth/password/reset/request", { method: "POST", body: JSON.stringify({ email }) });
}

export function confirmPasswordReset(token: string, newPassword: string): Promise<{ status: string }> {
  return request("/auth/password/reset/confirm", { method: "POST", body: JSON.stringify({ token, newPassword }) });
}

export function renewSession(currentPassword: string) {
  return request<{ expiresAt: string }>("/auth/session/renew", mutation("POST", { currentPassword }));
}

export function changePassword(currentPassword: string, newPassword: string): Promise<void> {
  return request("/auth/password/change", mutation("POST", { currentPassword, newPassword }));
}

export function activateInvitation(token: string, password: string): Promise<{ status: string }> {
  return request("/auth/activate", { method: "POST", body: JSON.stringify({ token, password }) });
}

export function logout(): Promise<void> {
  return request("/auth/logout", mutation("POST"));
}

export async function getPlatformSnapshot(): Promise<PlatformSnapshot> {
  const [summary, tenantResponse, userResponse, auditResponse] = await Promise.all([
    request<PlatformSummary>("/platform/summary"),
    request<{ items: TenantRecord[] }>("/platform/tenants"),
    request<{ items: PlatformUser[] }>("/platform/users"),
    request<{ items: AuditEvent[] }>("/platform/audit"),
  ]);
  return { summary, tenants: tenantResponse.items, users: userResponse.items, audit: auditResponse.items };
}

export function createTenant(input: { name: string; slug: string }): Promise<TenantRecord> {
  return request("/platform/tenants", mutation("POST", input));
}

export function setTenantStatus(tenantId: string, status: TenantRecord["status"], currentPassword: string): Promise<{ status: string }> {
  return request(`/platform/tenants/${tenantId}/status`, mutation("PATCH", { status, currentPassword }));
}

export function createInvitation(input: { tenantId: string; email: string; displayName: string; role: Membership["role"]; currentPassword: string }): Promise<{ user: PlatformUser; requiresActivation: boolean; activationToken?: string }> {
  return request("/platform/invitations", mutation("POST", input));
}

export function revokeInvitation(invitationId: string, currentPassword: string): Promise<void> {
  return request(`/platform/invitations/${encodeURIComponent(invitationId)}/revoke`, mutation("POST", { currentPassword }));
}

export function setUserStatus(userId: string, status: "active" | "suspended" | "deactivated", currentPassword: string): Promise<{ status: string }> {
  return request(`/platform/users/${userId}/status`, mutation("PATCH", { status, currentPassword }));
}

export function revokeUserSessions(userId: string, currentPassword: string): Promise<{ revokedSessions: number }> {
  return request(`/platform/users/${userId}/sessions/revoke`, mutation("POST", { currentPassword }));
}

export function setMembershipRole(tenantId: string, userId: string, role: Membership["role"], currentPassword: string): Promise<{ role: string }> {
  return request(`/platform/tenants/${tenantId}/users/${userId}`, mutation("PATCH", { role, currentPassword }));
}

function familiesPath(tenantId: string) {
  return `/tenants/${encodeURIComponent(tenantId)}/families`;
}

export async function listFamilies(tenantId: string, signal: AbortSignal) {
  const { items } = await request<{ items: Family[] }>(familiesPath(tenantId), { signal, cache: "no-store" });
  return items.filter((item) => item.tenantId === tenantId);
}

export async function getFamily(tenantId: string, familyId: string, signal: AbortSignal) {
  const path = `${familiesPath(tenantId)}/${encodeURIComponent(familyId)}`;
  const item = await request<Family>(path, { signal, cache: "no-store" });
  if (item.tenantId !== tenantId || item.id !== familyId) {
    throw new APIError("No pudimos verificar la familia seleccionada.", 404, "not_found");
  }
  return item;
}

export async function listGuardians(tenantId: string, signal: AbortSignal, familyId?: string) {
  const path = familyId
    ? `${familiesPath(tenantId)}/${encodeURIComponent(familyId)}/guardians`
    : `/tenants/${encodeURIComponent(tenantId)}/guardians`;
  const { items } = await request<{ items: Guardian[] }>(path, { signal, cache: "no-store" });
  return items;
}

export function createFamily(tenantId: string, name: string, key: string): Promise<Family> {
  return request(familiesPath(tenantId), mutation("POST", { name }, { "Idempotency-Key": key }));
}

export function renameFamily(family: Family, name: string): Promise<Family> {
  return request(`${familiesPath(family.tenantId)}/${encodeURIComponent(family.id)}`, mutation("PATCH", { name }));
}

export function setGuardianAssignment(family: Family, userId: string, assigned: boolean): Promise<void> {
  const path = `${familiesPath(family.tenantId)}/${encodeURIComponent(family.id)}/guardians/${encodeURIComponent(userId)}`;
  return request(path, mutation(assigned ? "PUT" : "DELETE"));
}

export type Plan = {
  code: "basic" | "family" | "professional";
  name: string;
  users: number;
  families: number;
  devices: number;
  historyDays: number;
  geofences: number;
  support: "standard" | "priority";
};

export type SimulationRecord = {
  eventId: string;
  outcome: "approved" | "failed";
  amountMinor: number;
  currency: string;
  createdAt: string;
};

export type Subscription = {
  tenantId: string;
  plan: Plan;
  plans: Plan[];
  usage: { families: number; users: number; devices: number; geofences: number };
  status: "trial" | "active" | "past_due" | "suspended" | "cancelled" | "terminated";
  paused: boolean;
  access: "full" | "read_only" | "blocked";
  periodStart: string;
  periodEnd: string;
  graceUntil?: string;
  updatedAt: string;
  version: number;
  simulationEnabled: boolean;
  recentSimulations?: SimulationRecord[];
  canCancel: boolean;
};

export type SubscriptionChange =
  | { action: "change_plan"; planCode: Plan["code"] }
  | { action: "pause" | "resume" | "cancel" }
  | { action: "simulate"; eventId: string; outcome: "approved" | "failed"; amountMinor: number; currency: string };

function subscriptionPath(tenantId: string, platform: boolean) {
  return `${platform ? "/platform" : ""}/tenants/${encodeURIComponent(tenantId)}/subscription`;
}

export function getSubscription(tenantId: string, platform: boolean, signal: AbortSignal) {
  return request<Subscription>(subscriptionPath(tenantId, platform), { signal, cache: "no-store" });
}

export function changeSubscription(snapshot: Subscription, change: SubscriptionChange, currentPassword: string) {
  const path = subscriptionPath(snapshot.tenantId, change.action !== "cancel");
  const auth = { version: snapshot.version, currentPassword };
  if (change.action === "cancel") return request<Subscription>(`${path}/cancel`, mutation("POST", auth));
  if (change.action === "simulate") {
    const { eventId, outcome, amountMinor, currency } = change;
    return request<Subscription>(`${path}/simulate`, mutation("POST", { ...auth, eventId, outcome, amountMinor, currency }));
  }
  return request<Subscription>(path, mutation("PATCH", { ...auth, ...change }));
}

export type FamilyDevice = {
  id: string;
  familyId: string;
  alias: string;
  appVersion: string;
  pairedAt: string;
  modules: string[];
  location?: LocationConsent;
  usage?: { available: boolean };
};

export type UsageDay = {
  day: string;
  minutes: number;
  partial: boolean;
  apps: { name: string; minutes: number }[];
  sharedAt: string;
  snapshot?: {
    observedAt: string;
    batteryPercent: number;
    charging: boolean;
    internet: "offline" | "validated" | "unverified";
  };
};

export type UsageHistory = { today: string; days: UsageDay[] };

export type LimitProposal = { revision: number; code?: string; expiresAt?: string };

export function getLimitProposal(family: Family, id: string, signal: AbortSignal) {
  return request<LimitProposal>(`${devicePath(family, id)}/usage/proposal`, { signal, cache: "no-store" });
}

export function sendLimitProposal(family: Family, id: string, revision: number, code: string) {
  return request<LimitProposal>(`${devicePath(family, id)}/usage/proposal`, mutation("POST", { revision, code }));
}

export function withdrawLimitProposal(family: Family, id: string, revision: number) {
  return request<LimitProposal>(`${devicePath(family, id)}/usage/proposal/${revision}`, mutation("DELETE"));
}

export function getUsage(family: Family, id: string, signal: AbortSignal) {
  return request<UsageHistory>(`${devicePath(family, id)}/usage`, { signal, cache: "no-store" });
}

export type LocationConsent = {
  geofences: boolean;
  id?: string;
  version: string;
  state: "off" | "pending" | "active" | "paused";
  grantedAt?: string;
};

export type LocationPoint = {
  event_id: string;
  captured_at: string;
  latitude: number;
  longitude: number;
  accuracy_m: number;
};

export type LocationPage = {
  latest?: { receivedAt: string; stale: boolean };
  retainedAfter: string;
  geofences?: Geofence[];
  events?: { id: string; geofenceId: string; type: "geofence.entered" | "geofence.exited"; occurredAt: string }[];
  consentId: string;
  items: LocationPoint[];
  next_cursor?: Pick<LocationPoint, "captured_at" | "event_id">;
};

export type Geofence = { id: string; name: string; radius: number; latitude: number; longitude: number };
export type ZoneInput = { eventId: string; name: string; radius: number };

export function createZone(family: Family, deviceId: string, consentId: string, input: ZoneInput) {
  return request<Geofence>(`${devicePath(family, deviceId)}/geofences`, mutation("POST", { consentId, ...input }));
}

export function removeZone(family: Family, deviceId: string, consentId: string, zoneId: string) {
  return request<void>(`${devicePath(family, deviceId)}/location-consents/${encodeURIComponent(consentId)}/geofences/${encodeURIComponent(zoneId)}`, mutation("DELETE"));
}

function devicePath(family: Family, id: string) {
  return `${familyResource(family)}/devices/${encodeURIComponent(id)}`;
}

export function watchLocation(family: Family, id: string) {
  return watchDevice(family, id, "locations");
}

export function watchUsage(family: Family, id: string) {
  return watchDevice(family, id, "usage");
}

function watchDevice(family: Family, id: string, topic: "locations" | "usage") {
  const endpoint = new URL(`${API_BASE_URL}${devicePath(family, id)}/${topic}/events`, window.location.href);
  endpoint.protocol = endpoint.protocol === "https:" ? "wss:" : "ws:";
  return new WebSocket(endpoint);
}

export function requestLocation(family: Family, deviceId: string) {
  return request<LocationConsent>(`${devicePath(family, deviceId)}/location-consents`, mutation("POST"));
}

export function stopLocation(family: Family, deviceId: string, consentId: string) {
  return request<void>(`${devicePath(family, deviceId)}/location-consents/${encodeURIComponent(consentId)}`, mutation("DELETE"));
}

export function getLocations(family: Family, id: string, signal: AbortSignal, cursor?: LocationPage["next_cursor"], day = "") {
  const params = new URLSearchParams({ limit: "30" });
  if (day) params.set("day", day);
  if (cursor) {
    params.set("before", cursor.captured_at);
    params.set("event_id", cursor.event_id);
  }
  return request<LocationPage>(`${devicePath(family, id)}/locations?${params}`, { signal, cache: "no-store" });
}

export type PairingCode = { id: string; code: string; expiresAt: string };

function familyResource(family: Family) {
  return `${familiesPath(family.tenantId)}/${encodeURIComponent(family.id)}`;
}

export async function listDevices(family: Family, signal: AbortSignal) {
  const { items } = await request<{ items: FamilyDevice[] }>(`${familyResource(family)}/devices`, { signal, cache: "no-store" });
  return items.filter((device) => device.familyId === family.id);
}

export function issuePairingCode(family: Family) {
  return request<PairingCode>(`${familyResource(family)}/pairing-codes`, mutation("POST"));
}

export function checkPairingCode(family: Family, id: string, signal: AbortSignal) {
  return request<{ pending: boolean }>(`${familyResource(family)}/pairing-codes/${encodeURIComponent(id)}`,
    { signal, cache: "no-store" });
}

export function cancelPairingCode(family: Family, id: string) {
  return request<void>(`${familyResource(family)}/pairing-codes/${encodeURIComponent(id)}`, mutation("DELETE"));
}

export function revokeDevice(family: Family, id: string, currentPassword: string) {
  return request<void>(`${familyResource(family)}/devices/${encodeURIComponent(id)}/revoke`,
    mutation("POST", { currentPassword }));
}
