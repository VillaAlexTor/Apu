"use client";

import {
  Activity,
  Building2,
  Clipboard,
  Layers3,
  KeyRound,
  LayoutDashboard,
  LogOut,
  Plus,
  Search,
  ShieldCheck,
  UserPlus,
  Users,
} from "lucide-react";
import { useRouter } from "next/navigation";
import Link from "next/link";
import { FormEvent, useMemo, useState } from "react";
import {
  APIError,
  createInvitation,
  createTenant,
  getPlatformSnapshot,
  logout,
  revokeInvitation,
  revokeUserSessions,
  setMembershipRole,
  setTenantStatus,
  setUserStatus,
  type AuthenticatedUser,
  type AuditEvent,
  type Membership,
  type PlatformSnapshot,
  type PlatformUser,
  type PendingInvitation,
  type TenantRecord,
} from "@/lib/api";

import { ActionDialog } from "@/components/admin/admin-controls";
import "@/components/family/family-panel.css";
import "@/app/admin/admin.css";
import { PlatformSubscription } from "./platform-subscription";

type View = "plans" | "overview" | "tenants" | "users" | "audit";
type Panel = "tenant" | "invitation" | null;

type Confirmation = {
  title: string;
  target: string;
  impact: string;
  action: string;
  danger?: boolean;
  apply: (password: string) => Promise<string>;
};

const roleLabels: Record<Membership["role"], string> = {
  tenant_owner: "Propietario", tenant_admin: "Administrador", guardian: "Tutor",
};

const statusLabels: Record<string, string> = {
  active: "Activo",
  invited: "Pendiente",
  suspended: "Suspendido",
  deactivated: "Desactivado",
};

const auditLabels: Record<string, string> = {
  "maintenance.expired_removed": "Credenciales vencidas eliminadas",
  "subscription.change_plan": "Plan actualizado",
  "subscription.pause": "Acceso pausado",
  "subscription.resume": "Pausa retirada",
  "subscription.cancel": "Renovación cancelada",
  "subscription.simulation_approved": "Pago simulado aprobado",
  "subscription.simulation_failed": "Pago simulado fallido",
  "auth.login.succeeded": "Inicio de sesión",
  "auth.logout": "Cierre de sesión",
  "platform.tenant.created": "Organización creada",
  "platform.tenant.status_changed": "Estado de organización actualizado",
  "platform.invitation.revoked": "Invitación revocada",
  "platform.user.invited": "Usuario invitado",
  "platform.user.status_changed": "Estado de usuario actualizado",
  "platform.user.sessions_revoked": "Sesiones revocadas",
  "platform.membership.role_changed": "Rol actualizado",
  "identity.invitation.accepted": "Invitación aceptada",
  "identity.platform_admin.created": "Administrador de plataforma creado",
};

export function PlatformDashboard({ user, initialSnapshot }: { user: AuthenticatedUser; initialSnapshot: PlatformSnapshot }) {
  const router = useRouter();
  const [snapshot, setSnapshot] = useState(initialSnapshot);
  const [view, setView] = useState<View>("overview");
  const [panel, setPanel] = useState<Panel>(null);
  const [query, setQuery] = useState("");
  const [busy, setBusy] = useState<string | null>(null);
  const [feedback, setFeedback] = useState<{ kind: "success" | "error"; text: string } | null>(null);
  const [confirmation, setConfirmation] = useState<Confirmation | null>(null);
  const [activationLink, setActivationLink] = useState<string | null>(null);

  const filteredTenants = useMemo(() => {
    const normalized = query.trim().toLowerCase();
    if (!normalized) return snapshot.tenants;
    return snapshot.tenants.filter((tenant) => [tenant.name, tenant.slug, tenant.ownerName, tenant.ownerEmail].some((value) => value?.toLowerCase().includes(normalized)));
  }, [query, snapshot.tenants]);

  const filteredUsers = useMemo(() => {
    const normalized = query.trim().toLowerCase();
    if (!normalized) return snapshot.users;
    return snapshot.users.filter((entry) => [entry.displayName, entry.email, entry.pendingInvitation?.tenantName ?? "", ...entry.memberships.map((item) => item.tenantName)].some((value) => value.toLowerCase().includes(normalized)));
  }, [query, snapshot.users]);

  async function refresh() {
    setSnapshot(await getPlatformSnapshot());
    router.refresh();
  }

  async function runMutation(key: string, action: () => Promise<unknown>, success: string) {
    setBusy(key);
    setFeedback(null);
    try {
      await action();
      await refresh();
      setFeedback({ kind: "success", text: success });
      return true;
    } catch (error) {
      setFeedback({ kind: "error", text: error instanceof APIError ? error.message : "No pudimos completar la acción." });
      return false;
    } finally {
      setBusy(null);
    }
  }

  async function handleCreateTenant(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const form = event.currentTarget;
    const data = new FormData(form);
    const created = await runMutation("create-tenant", () => createTenant({ name: String(data.get("name")), slug: String(data.get("slug")) }), "Organización creada y registrada en auditoría.");
    if (created) form.reset();
  }

  function handleInvite(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const form = event.currentTarget;
    const data = new FormData(form);
    const tenantId = String(data.get("tenantId"));
    const email = String(data.get("email")).trim();
    const displayName = String(data.get("displayName")).trim();
    const role = String(data.get("role")) as Membership["role"];
    const tenant = snapshot.tenants.find((record) => record.id === tenantId);
    if (!tenant) return;
    setConfirmation({
      title: "Confirmar invitación",
      target: tenant.name,
      impact: `${displayName} (${email}) recibirá el rol de ${roleLabels[role]}. Si la cuenta ya existe, tendrá acceso de inmediato.`,
      action: "Crear invitación",
      apply: async (currentPassword) => {
        const result = await createInvitation({ tenantId, displayName, email, role, currentPassword });
        if (result.activationToken) {
          setActivationLink(`${window.location.origin}/activar#token=${encodeURIComponent(result.activationToken)}`);
        }
        form.reset();
        return result.requiresActivation
          ? "Invitación creada. Copia el enlace antes de salir de esta vista."
          : "El usuario existente fue agregado a la organización.";
      },
    });
  }

  function changeTenant(tenant: TenantRecord, status: TenantRecord["status"]) {
    if (status === tenant.status) return setFeedback({ kind: "success", text: "La organización ya tiene ese estado." });
    setConfirmation({
      title: status === "active" ? "Reactivar organización" : status === "suspended" ? "Suspender organización" : "Desactivar organización",
      target: tenant.name,
      impact: status === "active"
        ? "Los usuarios recuperarán el acceso que permitan su rol y la vigencia del plan."
        : "Los usuarios perderán acceso a esta organización y se invalidarán los códigos de emparejamiento pendientes.",
      danger: status !== "active",
      action: "Guardar estado",
      apply: async (password) => {
        await setTenantStatus(tenant.id, status, password);
        return `Estado de ${tenant.name} actualizado.`;
      },
    });
  }

  async function confirmAction(data: FormData) {
    if (!confirmation) return;
    setFeedback(null);
    setActivationLink(null);
    const message = await confirmation.apply(String(data.get("currentPassword")));
    // A failed refresh must never prompt another submission of a committed change.
    try {
      await refresh();
      setFeedback({ kind: "success", text: message });
    } catch {
      setFeedback({ kind: "error", text: `${message} Actualiza la página para ver los datos más recientes.` });
    }
  }

  async function handleLogout() {
    setBusy("logout");
    try {
      await logout();
      router.replace("/");
      router.refresh();
    } catch (error) {
      setFeedback({ kind: "error", text: error instanceof APIError ? error.message : "No se pudo cerrar la sesión. Intenta nuevamente." });
      setBusy(null);
    }
  }

  async function copyActivationLink() {
    if (!activationLink) return;
    try {
      await navigator.clipboard.writeText(activationLink);
      setFeedback({ kind: "success", text: "Enlace de activación copiado." });
    } catch {
      setFeedback({ kind: "error", text: "Selecciona y copia el enlace manualmente." });
    }
  }

  const metrics = [
    [snapshot.summary.tenantsTotal, "Organizaciones"],
    [snapshot.summary.usersActive, "Usuarios activos"],
    [snapshot.summary.pendingInvitations, "Invitaciones"],
    [snapshot.summary.usersSuspended, "Suspendidos"],
  ] as const;

  return (
    <div className="platform-shell">
      <aside className="platform-rail">
        <div className="platform-brand"><span>APU</span><i aria-hidden="true" /></div>
        <nav aria-label="Navegación de plataforma">
          <NavButton active={view === "overview"} onClick={() => { setActivationLink(null); setView("overview"); }} icon={<LayoutDashboard />} label="Panorama" />
          <NavButton active={view === "tenants"} onClick={() => { setActivationLink(null); setView("tenants"); }} icon={<Building2 />} label="Organizaciones" />
          <NavButton active={view === "plans"} onClick={() => { setView("plans"); setActivationLink(null); setQuery(""); setPanel(null); setFeedback(null); }} icon={<Layers3 />} label="Planes" />
          <NavButton active={view === "users"} onClick={() => { setActivationLink(null); setView("users"); }} icon={<Users />} label="Usuarios" />
          <NavButton active={view === "audit"} onClick={() => { setActivationLink(null); setView("audit"); }} icon={<Activity />} label="Auditoría" />
        </nav>
        <div className="rail-account">
          <span>{user.displayName}</span>
          <small>Administrador de plataforma</small>
          <Link className="rail-security" href="/seguridad"><KeyRound aria-hidden="true" />Seguridad</Link>
          <button type="button" onClick={handleLogout} disabled={busy === "logout"}><LogOut aria-hidden="true" />{busy === "logout" ? "Cerrando…" : "Cerrar sesión"}</button>
        </div>
      </aside>

      <main className="platform-main">
        <header className="platform-header">
          <div><h1>{viewTitle(view)}</h1><p>{view === "plans" ? "Consulta el uso y gestiona el acceso de cada organización." : "Control operativo de clientes, accesos y registros de APU."}</p></div>
          <div className="platform-coordinate" aria-label="Contexto de operación"><span>LPB / PLATAFORMA</span><strong>{new Intl.DateTimeFormat("es-BO", { dateStyle: "medium", timeZone: "America/La_Paz" }).format(new Date())}</strong></div>
        </header>

        {view !== "plans" && <section className="metric-strip" aria-label="Resumen de plataforma">
          {metrics.map(([value, label]) => <div key={label}><strong>{value}</strong><span>{label}</span></div>)}
        </section>}

        {feedback && <div className={`platform-feedback is-${feedback.kind}`} role="status"><span className="registration-point" aria-hidden="true" />{feedback.text}</div>}
        {activationLink && <div className="activation-ticket"><div><strong>Enlace de activación de un solo uso</strong><code>{activationLink}</code></div><button type="button" onClick={copyActivationLink}><Clipboard aria-hidden="true" />Copiar enlace</button></div>}

        {view !== "plans" && <section className={`platform-toolbar${view === "audit" ? " is-audit" : ""}`} aria-label="Acciones y búsqueda">
          {view !== "audit" && <label className="platform-search"><Search aria-hidden="true" /><span className="sr-only">Buscar</span><input value={query} onChange={(event) => setQuery(event.target.value)} placeholder={view === "users" ? "Buscar usuario, correo u organización" : "Buscar organización o responsable"} /></label>}
          <div className="toolbar-actions">
            <button className="secondary-action" type="button" onClick={() => { setActivationLink(null); setPanel(panel === "invitation" ? null : "invitation"); }}><UserPlus aria-hidden="true" />Invitar usuario</button>
            <button className="primary-action" type="button" onClick={() => setPanel(panel === "tenant" ? null : "tenant")}><Plus aria-hidden="true" />Nueva organización</button>
          </div>
        </section>}

        {panel && <section className="platform-action-panel" aria-label={panel === "tenant" ? "Crear organización" : "Invitar usuario"}>
          {panel === "tenant" ? <TenantForm busy={busy === "create-tenant"} onSubmit={handleCreateTenant} onClose={() => setPanel(null)} /> : <InvitationForm tenants={snapshot.tenants} busy={busy === "invite-user"} onSubmit={handleInvite} onClose={() => setPanel(null)} />}
        </section>}

        {view === "overview" && <div className="overview-grid"><TenantTable tenants={filteredTenants.slice(0, 8)} busy={busy} onStatus={changeTenant} /><AuditRail events={snapshot.audit.slice(0, 7)} /></div>}
        {view === "tenants" && <TenantTable tenants={filteredTenants} busy={busy} onStatus={changeTenant} />}
        {view === "plans" && (snapshot.tenants.length ? (
          <PlatformSubscription tenants={filteredTenants} query={query} setQuery={setQuery} onChanged={() => {
            refresh().catch(() => setFeedback({ kind: "error", text: "Se guardó el cambio. Actualiza la página para ver la auditoría." }));
          }}>
            <AuditRail events={snapshot.audit.filter((event) => event.resourceType === "subscription").slice(0, 7)} />
          </PlatformSubscription>
        ) : <EmptyState icon={<Building2 />} title="Aún no hay organizaciones" text="Crea una organización desde Panorama para gestionar su plan." />)}
        {view === "users" && <UserTable users={filteredUsers} currentUserId={user.id} busy={busy}
          onStatus={(entry, status) => {
            if (entry.status === status) return setFeedback({ kind: "success", text: "La cuenta ya tiene ese estado." });
            setConfirmation({
              title: status === "active" ? "Reactivar cuenta" : status === "suspended" ? "Suspender cuenta" : "Desactivar cuenta",
              target: entry.email,
              impact: status === "active"
                ? "Podrá iniciar sesión con los permisos vigentes de sus organizaciones."
                : "Se cerrarán sus sesiones en todas las organizaciones y se invalidarán los enlaces de recuperación pendientes.",
              action: "Guardar estado", danger: status !== "active",
              apply: async (password) => {
                await setUserStatus(entry.id, status, password);
                return `Estado de ${entry.displayName} actualizado.`;
              },
            });
          }}
          onWithdraw={(entry, pending) => setConfirmation({
            title: "Revocar invitación", target: pending.tenantName, action: "Revocar invitación", danger: true,
            impact: `El enlace de ${entry.email} dejará de funcionar y se liberará una plaza. Podrás volver a invitar a esta persona.`,
            apply: async (password) => {
              await revokeInvitation(pending.id, password);
              return "Invitación revocada. La plaza está disponible.";
            },
          })}
          onRevoke={(entry) => setConfirmation({
            title: "Revocar sesiones", target: entry.email, action: "Revocar sesiones", danger: true,
            impact: "Se cerrarán todas las sesiones de esta cuenta. Para volver a entrar tendrá que iniciar sesión.",
            apply: async (password) => {
              await revokeUserSessions(entry.id, password);
              return `Sesiones de ${entry.displayName} revocadas.`;
            },
          })}
          onRole={(entry, membership, role) => {
            if (role === membership.role) return setFeedback({ kind: "success", text: "La cuenta ya tiene ese rol." });
            setConfirmation({
              title: "Cambiar rol", target: membership.tenantName, action: "Cambiar rol",
              impact: `${entry.email} pasará de ${roleLabels[membership.role]} a ${roleLabels[role]}. Se cerrarán todas sus sesiones.`,
              apply: async (password) => {
                await setMembershipRole(membership.tenantId, entry.id, role, password);
                return `Rol de ${entry.displayName} actualizado.`;
              },
            });
          }}
        />}
        {confirmation && <ActionDialog title={confirmation.title} organization={confirmation.target}
          action={confirmation.action} danger={confirmation.danger} onClose={() => setConfirmation(null)}
          onSubmit={confirmAction} onDenied={() => false}>
          <p>{confirmation.impact}</p>
          <label className="admin-field">Tu contraseña actual
            <input type="password" name="currentPassword" autoComplete="current-password" required />
          </label>
        </ActionDialog>}
        {view === "audit" && <AuditTable events={snapshot.audit} />}
      </main>
    </div>
  );
}

function NavButton({ active, onClick, icon, label }: { active: boolean; onClick: () => void; icon: React.ReactNode; label: string }) {
  return <button className={active ? "is-active" : ""} type="button" aria-pressed={active} onClick={onClick}>{icon}<span>{label}</span></button>;
}

function TenantForm({ busy, onSubmit, onClose }: { busy: boolean; onSubmit: (event: FormEvent<HTMLFormElement>) => void; onClose: () => void }) {
  return <form onSubmit={onSubmit}><div className="panel-heading"><div><h2>Nueva organización</h2><p>Crea el espacio del cliente; después podrás asignar su propietario.</p></div><button type="button" onClick={onClose}>Cerrar</button></div><div className="form-row"><label>Nombre de la organización<input name="name" required maxLength={160} placeholder="Ej. Fundación Illimani" /></label><label>Identificador<input name="slug" required maxLength={80} pattern="[a-z0-9]+(?:-[a-z0-9]+)*" placeholder="fundacion-illimani" /><small>Minúsculas, números y guiones.</small></label><button className="primary-action" disabled={busy}>{busy ? "Creando…" : "Crear organización"}</button></div></form>;
}

function InvitationForm({ tenants, busy, onSubmit, onClose }: { tenants: TenantRecord[]; busy: boolean; onSubmit: (event: FormEvent<HTMLFormElement>) => void; onClose: () => void }) {
  return <form onSubmit={onSubmit}><div className="panel-heading"><div><h2>Invitar usuario</h2><p>Asigna la organización y el rol desde el inicio.</p></div><button type="button" onClick={onClose}>Cerrar</button></div>{tenants.length === 0 ? <div className="inline-empty">Primero crea una organización para poder asignar usuarios.</div> : <div className="form-row invite-row"><label>Organización<select name="tenantId" required defaultValue=""><option value="" disabled>Selecciona una organización</option>{tenants.filter((tenant) => tenant.status === "active").map((tenant) => <option key={tenant.id} value={tenant.id}>{tenant.name}</option>)}</select></label><label>Nombre completo<input name="displayName" required maxLength={160} placeholder="Nombre de la persona" /></label><label>Correo electrónico<input name="email" required type="email" placeholder="nombre@organizacion.bo" /></label><label>Rol<select name="role" defaultValue="tenant_owner"><option value="tenant_owner">Propietario</option><option value="tenant_admin">Administrador</option><option value="guardian">Tutor</option></select></label><button className="primary-action" disabled={busy}>{busy ? "Preparando…" : "Crear invitación"}</button></div>}</form>;
}

function TenantTable({ tenants, busy, onStatus }: { tenants: TenantRecord[]; busy: string | null; onStatus: (tenant: TenantRecord, status: TenantRecord["status"]) => void }) {
  if (tenants.length === 0) return <EmptyState icon={<Building2 />} title="Aún no hay organizaciones" text="Crea la primera organización y luego invita a su propietario." />;
  return <section className="data-region"><div className="region-heading"><h2>Organizaciones</h2><span>{tenants.length} registros</span></div><div className="table-scroll"><table className="tenant-table"><thead><tr><th>Organización</th><th>Responsable</th><th>Usuarios</th><th>Sesiones</th><th>Estado y acción</th></tr></thead><tbody>{tenants.map((tenant) => <tr key={tenant.id}><td><strong>{tenant.name}</strong><small>{tenant.slug}</small></td><td>{tenant.ownerName ? <><span>{tenant.ownerName}</span><small>{tenant.ownerEmail}</small></> : <span className="muted">Sin propietario</span>}</td><td className="tabular">{tenant.userCount}</td><td className="tabular">{tenant.activeSessions}</td><td><form className="row-action" onSubmit={(event) => { event.preventDefault(); const status = String(new FormData(event.currentTarget).get("status")) as TenantRecord["status"]; onStatus(tenant, status); }}><span className={`status-mark is-${tenant.status}`}>{statusLabels[tenant.status]}</span><select name="status" key={tenant.status} defaultValue={tenant.status} aria-label={`Estado de ${tenant.name}`}><option value="active">Activo</option><option value="suspended">Suspendido</option><option value="deactivated">Desactivado</option></select><button disabled={busy === `tenant-${tenant.id}`}>{busy === `tenant-${tenant.id}` ? "Guardando…" : "Guardar"}</button></form></td></tr>)}</tbody></table></div></section>;
}

function UserTable({
  users, currentUserId, busy, onStatus, onRevoke, onRole, onWithdraw,
}: {
  users: PlatformUser[];
  currentUserId: string;
  busy: string | null;
  onStatus: (user: PlatformUser, status: "active" | "suspended" | "deactivated") => void;
  onRevoke: (user: PlatformUser) => void;
  onRole: (user: PlatformUser, membership: Membership, role: Membership["role"]) => void;
  onWithdraw: (user: PlatformUser, invitation: PendingInvitation) => void;
}) {
  if (users.length === 0) return <EmptyState icon={<Users />} title="Sin usuarios para mostrar" text="Revisa la búsqueda o invita al propietario de una organización." />;
  const expiry = new Intl.DateTimeFormat("es-BO", {
    dateStyle: "medium", timeStyle: "short", timeZone: "America/La_Paz",
  });
  return (
    <section className="data-region">
      <div className="region-heading"><h2>Usuarios y permisos</h2><span>{users.length} registros</span></div>
      <div className="table-scroll">
        <table className="user-table">
          <thead><tr><th>Usuario</th><th>Organización y rol</th><th>Sesiones</th><th>Estado</th><th>Control</th></tr></thead>
          <tbody>
            {users.map((entry) => {
              const pending = entry.pendingInvitation;
              const unclaimed = entry.status === "invited";
              return (
                <tr key={entry.id}>
                  <td>
                    <strong>{entry.displayName}</strong><small>{entry.email}</small>
                    {entry.platformRole && <small className="platform-role">{entry.platformRole}</small>}
                  </td>
                  <td>
                    {pending && (
                      <>
                        <strong>{pending.tenantName} · {roleLabels[pending.role]}</strong>
                        <small>Vence el <time dateTime={pending.expiresAt}>{expiry.format(new Date(pending.expiresAt))}</time> (La Paz)</small>
                      </>
                    )}
                    {!pending && entry.memberships.length === 0 && (
                      <span className="muted">{unclaimed ? "Sin invitación vigente" : "Sin organización"}</span>
                    )}
                    {entry.memberships.map((membership) => (
                      <form className="membership-line" key={membership.tenantId} onSubmit={(event) => {
                        event.preventDefault();
                        const role = String(new FormData(event.currentTarget).get("role")) as Membership["role"];
                        onRole(entry, membership, role);
                      }}>
                        <span>{membership.tenantName}</span>
                        <select name="role" key={membership.role} defaultValue={membership.role}
                          aria-label={`Rol de ${entry.displayName} en ${membership.tenantName}`}>
                          <option value="tenant_owner">Propietario</option>
                          <option value="tenant_admin">Administrador</option>
                          <option value="guardian">Tutor</option>
                        </select>
                        <button disabled={busy === `role-${entry.id}-${membership.tenantId}`}>Guardar rol</button>
                      </form>
                    ))}
                  </td>
                  <td className="tabular">{entry.activeSessions}</td>
                  <td><span className={`status-mark is-${entry.status}`}>{unclaimed && !pending ? "Sin activar" : statusLabels[entry.status]}</span></td>
                  <td>
                    {pending ? (
                      <div className="user-controls">
                        <button type="button" className="danger-text" onClick={() => onWithdraw(entry, pending)}>Revocar invitación</button>
                      </div>
                    ) : unclaimed ? (
                      <span className="muted">Puedes volver a invitar.</span>
                    ) : (
                      <form className="user-controls" onSubmit={(event) => {
                        event.preventDefault();
                        const status = String(new FormData(event.currentTarget).get("status")) as "active" | "suspended" | "deactivated";
                        onStatus(entry, status);
                      }}>
                        <select name="status" key={entry.status} defaultValue={entry.status} disabled={entry.id === currentUserId}
                          aria-label={`Cambiar estado de ${entry.displayName}`}>
                          <option value="active">Activo</option>
                          <option value="suspended">Suspendido</option>
                          <option value="deactivated">Desactivado</option>
                        </select>
                        <button disabled={entry.id === currentUserId || busy === `user-${entry.id}`}>Guardar estado</button>
                        <button className="danger-text" type="button" disabled={entry.id === currentUserId || entry.activeSessions === 0 || busy === `sessions-${entry.id}`}
                          onClick={() => onRevoke(entry)}><KeyRound aria-hidden="true" />Revocar sesiones</button>
                      </form>
                    )}
                  </td>
                </tr>
              );
            })}
          </tbody>
        </table>
      </div>
    </section>
  );
}

function AuditRail({ events }: { events: AuditEvent[] }) {
  return <aside className="audit-rail"><div className="region-heading"><h2>Actividad reciente</h2><ShieldCheck aria-hidden="true" /></div>{events.length === 0 ? <p className="muted">Las acciones administrativas aparecerán aquí.</p> : events.map((event) => <AuditItem key={event.id} event={event} />)}</aside>;
}

function AuditTable({ events }: { events: AuditEvent[] }) {
  if (events.length === 0) return <EmptyState icon={<Activity />} title="Sin registros de auditoría" text="Las acciones de plataforma se registrarán automáticamente." />;
  return <section className="data-region"><div className="region-heading"><h2>Registro de auditoría</h2><span>{events.length} eventos recientes</span></div><div className="audit-list">{events.map((event) => <AuditItem key={event.id} event={event} detailed />)}</div></section>;
}

function AuditItem({ event, detailed = false }: { event: AuditEvent; detailed?: boolean }) {
  const when = new Intl.DateTimeFormat("es-BO", { dateStyle: detailed ? "medium" : undefined, timeStyle: "short", timeZone: "America/La_Paz" }).format(new Date(event.occurredAt));
  return <article className="audit-event"><span className="registration-point" aria-hidden="true" /><div><strong>{auditLabels[event.action] ?? event.action}</strong><p>{event.tenantName ?? event.actorEmail ?? "Sistema APU"}</p>{detailed && <small>{event.actorEmail ?? "Proceso del sistema"} · {event.resourceType}</small>}</div><time dateTime={event.occurredAt}>{when}</time></article>;
}

function EmptyState({ icon, title, text }: { icon: React.ReactNode; title: string; text: string }) {
  return <section className="empty-state">{icon}<h2>{title}</h2><p>{text}</p></section>;
}

function viewTitle(view: View) {
  return { plans: "Planes y suscripciones", overview: "Operación de plataforma", tenants: "Organizaciones", users: "Usuarios y permisos", audit: "Auditoría operacional" }[view];
}
