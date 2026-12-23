"use client";

import { Building2, CalendarDays, RefreshCw, ShieldCheck, UsersRound } from "lucide-react";
import { useCallback, useEffect, useRef, useState } from "react";
import { APIError, getFamily, listFamilies, type Family, type Membership } from "@/lib/api";
import { errorMessage, FamilyList, LoadError, matchesName } from "./family-controls";
import { DeviceDirectory, type PairingCache } from "./device-directory";
import { FamilyPanel } from "./family-panel";

const date = new Intl.DateTimeFormat("es-BO", { dateStyle: "long", timeZone: "America/La_Paz" });

export function GuardianDashboard({ name, organizations, canManage }: {
  name: string;
  organizations: Membership[];
  canManage: boolean;
}) {
  return (
    <FamilyPanel name={name} organizations={organizations} otherPanel={canManage ? "/admin" : undefined}>
      {(organization) => organization
        ? <MyFamilies key={organization.tenantId} organization={organization} />
        : <AccessUnavailable />}
    </FamilyPanel>
  );
}

function AccessUnavailable() {
  return (
    <section className="admin-state" role="alert">
      <h1>Acceso no disponible</h1>
      <p>Ya no tienes acceso de tutor en esta organización.</p>
      <a href="/familia">Volver a consultar mis permisos</a>
    </section>
  );
}

function MyFamilies({ organization }: { organization: Membership }) {
  const { tenantId, tenantName } = organization;
  const pairing = useRef<ReturnType<PairingCache>>(new Map());
  const getPairingCache = useCallback(() => pairing.current, []);
  const [families, setFamilies] = useState<Family[] | null>(null);
  const [query, setQuery] = useState("");
  const [selectedId, setSelectedId] = useState("");
  const [revision, setRevision] = useState(0);
  const [error, setError] = useState("");
  const [denied, setDenied] = useState(false);
  const [notice, setNotice] = useState("");

  const refresh = useCallback(() => {
    setFamilies(null);
    setError("");
    setNotice("");
    setRevision((current) => current + 1);
  }, []);

  const handleDenied = useCallback((cause: unknown) => {
    if (!(cause instanceof APIError) || ![401, 403].includes(cause.status)) return false;
    pairing.current.clear();
    if (cause.code === "subscription_inactive") {
      setFamilies(null);
      setError("El acceso está suspendido. Contacta con el propietario de la organización.");
      return true;
    }
    setDenied(true);
    if (cause.status === 401) window.location.replace("/");
    return true;
  }, []);

  useEffect(() => {
    const controller = new AbortController();
    listFamilies(tenantId, controller.signal).then((items) => {
      if (controller.signal.aborted) return;
      for (const id of pairing.current.keys()) {
        if (!items.some((family) => family.id === id)) pairing.current.delete(id);
      }
      setFamilies(items.sort((a, b) => a.name.localeCompare(b.name, "es")));
    }).catch((cause) => {
      if (!controller.signal.aborted && !handleDenied(cause)) setError(errorMessage(cause));
    });
    return () => controller.abort();
  }, [tenantId, revision, handleDenied]);

  useEffect(() => {
    // Assignments can be revoked while the guardian is away.
    function revalidate() {
      if (document.visibilityState === "visible" && !denied) refresh();
    }
    document.addEventListener("visibilitychange", revalidate);
    return () => document.removeEventListener("visibilitychange", revalidate);
  }, [refresh, denied]);

  const removeUnavailable = useCallback((id: string) => {
    pairing.current.delete(id);
    setFamilies((items) => items?.filter((item) => item.id !== id) ?? null);
    setNotice("Una familia ya no está disponible. Se actualizó tu lista.");
  }, []);

  if (denied) return <AccessUnavailable />;
  const visible = families?.filter((item) => matchesName(item.name, query)) ?? [];
  const selected = visible.find((item) => item.id === selectedId) ?? visible[0];

  return (
    <div className="guardian-view">
      <header className="admin-title">
        <h1>Mis familias</h1>
        <button type="button" className="admin-button" onClick={refresh} disabled={!families && !error}>
          <RefreshCw aria-hidden="true" />Actualizar
        </button>
      </header>
      {notice && <p className="admin-notice" role="status">{notice}</p>}
      {error ? <LoadError message={error} retry={refresh} /> :
        !families ? <p role="status" className="admin-state">Cargando tus familias…</p> :
        !families.length ? (
          <section className="guardian-empty" role="status">
            <UsersRound aria-hidden="true" />
            <h2>Aún no tienes familias asignadas</h2>
            <p>Si esperabas ver una familia, pide al administrador de <strong>{tenantName}</strong> que revise tu asignación.</p>
          </section>
        ) : (
          <div className="admin-workspace">
            <FamilyList
              title="Familias asignadas" empty="No tienes familias asignadas."
              items={visible} total={families.length} selectedId={selected?.id}
              query={query} onQuery={setQuery} onSelect={setSelectedId}
            />
            {selected ? (
              <FamilyDetail key={selected.id} familyId={selected.id} organization={organization} pairing={getPairingCache}
                onDenied={handleDenied} onUnavailable={removeUnavailable} />
            ) : (
              <div className="guardian-empty" role="status">
                <p>Prueba con otro nombre o vuelve a la lista completa.</p>
                <button className="admin-button" onClick={() => setQuery("")}>Limpiar búsqueda</button>
              </div>
            )}
          </div>
        )}
    </div>
  );
}

function FamilyDetail({ familyId, organization, onDenied, onUnavailable, pairing }: {
  pairing: PairingCache;
  familyId: string;
  organization: Membership;
  onDenied: (error: unknown) => boolean;
  onUnavailable: (id: string) => void;
}) {
  const [family, setFamily] = useState<Family | null>(null);
  const [error, setError] = useState("");
  const [attempt, setAttempt] = useState(0);
  const { tenantId, tenantName } = organization;

  useEffect(() => {
    const controller = new AbortController();
    getFamily(tenantId, familyId, controller.signal).then((result) => {
      if (!controller.signal.aborted) setFamily(result);
    }).catch((cause) => {
      if (controller.signal.aborted || onDenied(cause)) return;
      if (cause instanceof APIError && cause.status === 404) onUnavailable(familyId);
      else setError(errorMessage(cause));
    });
    return () => controller.abort();
  }, [tenantId, familyId, attempt, onDenied, onUnavailable]);

  if (error) return <LoadError message={error} retry={() => { setError(""); setAttempt((value) => value + 1); }} />;
  if (!family) return <p role="status" className="admin-state">Cargando el detalle familiar…</p>;

  return (
    <section className="admin-detail guardian-detail" aria-labelledby="family-name">
      <header>
        <h2 id="family-name" aria-live="polite">{family.name}</h2>
        <p><Building2 aria-hidden="true" />{tenantName}</p>
      </header>
      <dl>
        <div>
          <dt><ShieldCheck aria-hidden="true" />Tu acceso</dt>
          <dd>Tutor</dd>
        </div>
        <div>
          <dt><CalendarDays aria-hidden="true" />Fecha de creación</dt>
          <dd><time dateTime={family.createdAt}>{date.format(new Date(family.createdAt))}</time></dd>
        </div>
        <div>
          <dt><RefreshCw aria-hidden="true" />Última actualización</dt>
          <dd><time dateTime={family.updatedAt}>{date.format(new Date(family.updatedAt))}</time></dd>
        </div>
      </dl>
      <DeviceDirectory pairing={pairing} family={family} organization={tenantName} onDenied={onDenied} onUnavailable={onUnavailable} />
    </section>
  );
}
