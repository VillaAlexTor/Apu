import type { Metadata } from "next";
import { redirect } from "next/navigation";
import { Suspense } from "react";
import { GuardianDashboard } from "@/components/family/guardian-dashboard";
import { getServerSession } from "@/lib/server-api";
import "./familia.css";

export const metadata: Metadata = {
  title: "Mis familias | APU",
  description: "Consulta las familias que tienes asignadas como tutor.",
};

export default function FamilyPage() {
  return (
    <Suspense fallback={<main className="admin-loading" role="status">Cargando el panel familiar…</main>}>
      <ProtectedFamilies />
    </Suspense>
  );
}

async function ProtectedFamilies() {
  const session = await getServerSession();
  if (!session) redirect("/");

  const { user } = session;
  const organizations = user.platformRole ? [] : user.memberships.filter(({ role }) => role === "guardian");
  // A user may administer one organization and be a guardian in another.
  const canManage = session.redirect === "/admin" && organizations.length > 0;
  if (session.redirect !== "/familia" && !canManage) redirect(session.redirect);

  return <GuardianDashboard key={user.id} name={user.displayName} organizations={organizations} canManage={canManage} />;
}
