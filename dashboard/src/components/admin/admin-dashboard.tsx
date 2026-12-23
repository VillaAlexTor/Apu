"use client";

import { Pencil, Plus, RefreshCw } from "lucide-react";
import { useCallback, useEffect, useRef, useState } from "react";
import { APIError, createFamily, listFamilies, renameFamily, type Family, type Membership } from "@/lib/api";
import { DeviceDirectory } from "@/components/family/device-directory";
import { FamilyPanel } from "@/components/family/family-panel";
import { errorMessage, FamilyList, LoadError, matchesName } from "@/components/family/family-controls";
import { ActionDialog } from "./admin-controls";
import { useSubscription } from "@/components/subscription/use-subscription";
import { SubscriptionPanel } from "@/components/subscription/subscription-panel";
import { GuardianDirectory } from "./guardian-directory";

const byName = (a: Family, b: Family) => a.name.localeCompare(b.name, "es");

export function AdminDashboard({ name, organizations, canViewFamilies }: {
  name: string;
  organizations: Membership[];
  canViewFamilies: boolean;
}) {
  return (
    <FamilyPanel name={name} organizations={organizations} otherPanel={canViewFamilies ? "/familia" : undefined}>
      {(organization) => organization ? <Workspace key={organization.tenantId} organization={organization} /> : <AccessDenied />}
    </FamilyPanel>
  );
}

function AccessDenied() {
  return (
    <section className="admin-state" role="alert">
      <h1>Acceso no disponible</h1>
      <p>Tu cuenta no tiene permiso para administrar las familias de esta organización.</p>
      <a href="/admin">Volver a consultar mis permisos</a>
    </section>
  );
}

function Workspace({ organization }: { organization: Membership }) {
  const { tenantId, tenantName } = organization;
  const plan = useSubscription(tenantId, false);
  const locked = plan.snapshot?.access !== "full";
  const atLimit = plan.snapshot && plan.snapshot.usage.families >= plan.snapshot.plan.families;
  const [families, setFamilies] = useState<Family[] | null>(null);
  const [selectedId, setSelectedId] = useState("");
  const [query, setQuery] = useState("");
  const [revision, setRevision] = useState(0);
  const [failure, setFailure] = useState("");
  const [denied, setDenied] = useState(false);
  const [notice, setNotice] = useState("");
  const [editor, setEditor] = useState<Family | "new" | null>(null);
  const retry = useRef<{ name: string; key: string } | null>(null);

  const onDenied = useCallback((error: unknown) => {
    if (!(error instanceof APIError) || ![401, 403].includes(error.status)) return false;
    if (error.code === "subscription_inactive") return false;
    setDenied(true);
    if (error.status === 401) window.location.replace("/");
    return true;
  }, []);

  useEffect(() => {
    const controller = new AbortController();
    listFamilies(tenantId, controller.signal).then((items) => {
      if (!controller.signal.aborted) setFamilies(items.sort(byName));
    }).catch((error) => {
      if (!controller.signal.aborted && !onDenied(error)) setFailure(errorMessage(error));
    });
    return () => controller.abort();
  }, [tenantId, revision, onDenied]);

  function refresh() {
    plan.refresh();
    setNotice("");
    setFailure("");
    setFamilies(null);
    setRevision((current) => current + 1);
  }

  async function saveFamily(data: FormData) {
    const name = String(data.get("name") ?? "").trim();
    if (!name || /\p{Cc}/u.test(name) || [...name].length > 160) {
      throw new APIError("Escribe un nombre de familia de 1 a 160 caracteres.", 400, "invalid_family_name");
    }
    if (!editor) return;
    let saved: Family;
    if (editor === "new") {
      if (retry.current?.name !== name) retry.current = { name, key: crypto.randomUUID() };
      saved = await createFamily(tenantId, name, retry.current.key);
      retry.current = null;
      plan.refresh();
    } else {
      saved = await renameFamily(editor, name);
    }
    setFamilies((items) => [...(items ?? []).filter((item) => item.id !== saved.id), saved].sort(byName));
    setQuery("");
    setSelectedId(saved.id);
    setNotice(editor === "new" ? "Familia creada." : "Nombre actualizado.");
  }

  if (denied) return <AccessDenied />;
  const filtered = families?.filter((entry) => matchesName(entry.name, query)) ?? [];
  const selected = families?.find((item) => item.id === selectedId) ?? families?.[0];
  const creating = editor === "new";

  return (
    <>
      <header className="admin-title">
        <h1>Familias y tutores</h1>
        <div>
          <button className="admin-button admin-refresh" aria-label="Actualizar datos" title="Actualizar datos"
            onClick={refresh} disabled={!families && !failure}><RefreshCw aria-hidden="true" /></button>
          <button className="admin-button primary" onClick={() => setEditor("new")} disabled={!families || locked || Boolean(atLimit)}>
            <Plus aria-hidden="true" />Nueva familia
          </button>
        </div>
      </header>
      <SubscriptionPanel name={tenantName} state={plan} />
      {plan.snapshot && (locked || atLimit) && (
        <p className="plan-warning" role="status">
          {locked ? "El acceso está limitado. Puedes consultar las familias y desvincular tutores." :
            "Has alcanzado el límite de familias. Solicita un plan con mayor capacidad para añadir otra."}
        </p>
      )}
      {notice && <div className="admin-notice" role="status">{notice}</div>}
      {failure ? <LoadError message={failure} retry={refresh} /> : !families ?
        <p className="admin-state" role="status">Cargando familias…</p> : (
        <div className="admin-workspace">
          <FamilyList
            title="Familias" empty="Crea la primera familia para empezar a asignar tutores."
            items={filtered} total={families.length} selectedId={selected?.id}
            query={query} onQuery={setQuery} onSelect={(id) => { setSelectedId(id); setNotice(""); }}
          />
          <section className="admin-detail" aria-label="Familia seleccionada y tutores">
            {selected && (
              <header className="admin-family-heading">
                <h2>{selected.name}</h2>
                <button type="button" className="admin-button" disabled={locked} onClick={() => setEditor(selected)}>
                  <Pencil aria-hidden="true" />Renombrar
                </button>
              </header>
            )}
            <GuardianDirectory key={selected?.id ?? "empty"} organization={organization} family={selected} locked={locked} onDenied={onDenied} />
            {selected && <DeviceDirectory key={`device-${selected.id}`} admin locked={locked} family={selected}
              organization={tenantName} onDenied={onDenied} onChanged={plan.refresh} />}
          </section>
        </div>
      )}
      {editor && (
        <ActionDialog title={creating ? "Nueva familia" : "Renombrar familia"} organization={tenantName}
          action={creating ? "Crear familia" : "Guardar cambios"} onClose={() => setEditor(null)} onSubmit={saveFamily} onDenied={onDenied}>
          <label className="admin-field">Nombre de la familia
            <input name="name" defaultValue={creating ? "" : editor.name} autoComplete="off" required />
          </label>
        </ActionDialog>
      )}
    </>
  );
}
