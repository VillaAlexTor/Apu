import type { Metadata } from "next";
import { redirect } from "next/navigation";
import { Suspense } from "react";
import { AdminDashboard } from "@/components/admin/admin-dashboard";
import { getServerSession } from "@/lib/server-api";
import "./admin.css";

export const metadata: Metadata = {
  title: "Familias y tutores | APU",
  description: "Administración de familias y acceso de tutores.",
};

export default function AdminPage() {
  return <Suspense fallback={<main className="admin-loading" role="status">Cargando administración…</main>}><ProtectedAdmin /></Suspense>;
}

async function ProtectedAdmin() {
  const session = await getServerSession();
  if (!session) redirect("/");
  if (session.redirect !== "/admin") redirect(session.redirect);
  const { user } = session;
  const organizations = user.platformRole ? [] : user.memberships.filter(
    ({ role }) => role === "tenant_admin" || role === "tenant_owner",
  );
  const canViewFamilies = !user.platformRole && user.memberships.some(({ role }) => role === "guardian");
  return <AdminDashboard key={user.id} name={user.displayName} organizations={organizations} canViewFamilies={canViewFamilies} />;
}
