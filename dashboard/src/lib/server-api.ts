import "server-only";

import { cookies } from "next/headers";
import { sessionHeader } from "@/lib/auth-cookies";
import type { PlatformSnapshot, SessionResult } from "@/lib/api";

const INTERNAL_API_BASE_URL = process.env.APU_INTERNAL_API_URL ?? process.env.NEXT_PUBLIC_API_BASE_URL ?? "http://localhost:8081/api/v1";

async function serverRequest<T>(path: string): Promise<{ status: number; data?: T }> {
  const cookieHeader = sessionHeader(await cookies());
  if (!cookieHeader) return { status: 401 };
  const response = await fetch(`${INTERNAL_API_BASE_URL}${path}`, {
    cache: "no-store",
    redirect: "error",
    headers: { Cookie: cookieHeader },
  });
  if (!response.ok) return { status: response.status };
  return { status: response.status, data: (await response.json()) as T };
}

export async function getServerSession(): Promise<SessionResult | null> {
  const response = await serverRequest<SessionResult>("/auth/me");
  return response.status === 200 && response.data ? response.data : null;
}

export async function getServerPlatformSnapshot(): Promise<PlatformSnapshot | null> {
  const [summary, tenants, users, audit] = await Promise.all([
    serverRequest<PlatformSnapshot["summary"]>("/platform/summary"),
    serverRequest<{ items: PlatformSnapshot["tenants"] }>("/platform/tenants"),
    serverRequest<{ items: PlatformSnapshot["users"] }>("/platform/users"),
    serverRequest<{ items: PlatformSnapshot["audit"] }>("/platform/audit"),
  ]);
  if (!summary.data || !tenants.data || !users.data || !audit.data) return null;
  return { summary: summary.data, tenants: tenants.data.items, users: users.data.items, audit: audit.data.items };
}
