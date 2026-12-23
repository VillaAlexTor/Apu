"use client";

import { UserRoundMinus, UserRoundPlus } from "lucide-react";
import { useEffect, useState } from "react";
import { listGuardians, setGuardianAssignment, type Family, type Guardian, type Membership } from "@/lib/api";
import { errorMessage, LoadError, matchesName, SearchField } from "@/components/family/family-controls";
import { ActionDialog } from "./admin-controls";

type Props = {
  organization: Membership;
  family?: Family;
  locked: boolean;
  onDenied: (error: unknown) => boolean;
};

type Entry = Guardian & { assigned: boolean };
type Filter = "all" | "assigned" | "available";

function mergeDirectory(active: Guardian[], linked: Guardian[]): Entry[] {
  const entries = new Map<string, Entry>();
  for (const tutor of active) entries.set(tutor.userId, { ...tutor, assigned: false });
  // A suspended tutor can still have a link that the administrator needs to remove.
  for (const tutor of linked) entries.set(tutor.userId, { ...tutor, assigned: true });
  return [...entries.values()].sort((a, b) =>
    Number(b.assigned) - Number(a.assigned) || a.displayName.localeCompare(b.displayName, "es"),
  );
}

function initials(name: string) {
  const parts = name.trim().split(/\s+/);
  return [parts[0], ...(parts.length > 1 ? parts.slice(-1) : [])].map((part) => [...part][0]).join("").toLocaleUpperCase("es");
}

export function GuardianDirectory({ organization, family, locked, onDenied }: Props) {
  const { tenantId, tenantName } = organization;
  const [entries, setEntries] = useState<Entry[] | null>(null);
  const [query, setQuery] = useState("");
  const [filter, setFilter] = useState<Filter>("all");
  const [target, setTarget] = useState<Entry | null>(null);
  const [revision, setRevision] = useState(0);
  const [failure, setFailure] = useState("");
  const [notice, setNotice] = useState("");
  const familyId = family?.id;

  useEffect(() => {
    const controller = new AbortController();
    const { signal } = controller;
    Promise.all([
      listGuardians(tenantId, signal),
      familyId ? listGuardians(tenantId, signal, familyId) : [],
    ]).then(([active, linked]) => {
      if (!signal.aborted) setEntries(mergeDirectory(active, linked));
    }).catch((error) => {
      if (!signal.aborted && !onDenied(error)) setFailure(errorMessage(error));
    });
    return () => controller.abort();
  }, [tenantId, familyId, revision, onDenied]);

  function reload() {
    setFailure("");
    setEntries(null);
    setRevision((current) => current + 1);
  }

  async function confirm() {
    if (!target || !family) return;
    await setGuardianAssignment(family, target.userId, !target.assigned);
    setNotice(target.assigned ? "Tutor desvinculado de esta familia." : "Tutor asignado a esta familia.");
    reload();
  }

  if (failure) return <LoadError message={failure} retry={reload} />;
  if (!entries) return <p className="admin-state" role="status">Cargando tutores…</p>;

  const assigned = entries.filter((entry) => entry.assigned).length;
  const filters = [
    ["all", "Todos", entries.length],
    ["assigned", "Asignados", assigned],
    ["available", "Disponibles", entries.length - assigned],
  ] as const;
  const visible = entries.filter((entry) =>
    (filter === "all" || entry.assigned === (filter === "assigned")) && matchesName(entry.displayName, query),
  );
  const empty = !entries.length ? "Todavía no hay tutores en esta organización."
    : query.trim() ? "No hay tutores que coincidan con la búsqueda."
    : filter === "assigned" ? "Esta familia aún no tiene tutores asignados."
    : "Todos los tutores disponibles ya están asignados.";

  return (
    <div className="admin-directory">
      <header>
        <h2>Tutores</h2>
        <SearchField label="Buscar tutor" value={query} onChange={setQuery} />
      </header>
      {family && (
        <div className="admin-filters" role="group" aria-label="Filtrar tutores">
          {filters.map(([value, label, count]) => (
            <button key={value} aria-pressed={filter === value} onClick={() => { setFilter(value); setNotice(""); }}>
              {label} <span>{count}</span>
            </button>
          ))}
        </div>
      )}
      {notice && <p role="status" className="admin-notice">{notice}</p>}
      {visible.length === 0 && <p className="admin-state">{empty}</p>}
      <ul>
        {visible.map((entry) => (
          <li key={entry.userId}>
            <span className="admin-initials" aria-hidden="true">{initials(entry.displayName)}</span>
            <strong>{entry.displayName}</strong>
            <span className={entry.active ? entry.assigned ? "linked" : "available" : "inactive"}>
              {!entry.active ? "Asignado · Inactivo" : entry.assigned ? "Asignado" : "Disponible"}
            </span>
            {family && (
              <button type="button" className={entry.assigned ? "admin-button unlink" : "admin-button"}
                aria-label={`${entry.assigned ? "Desvincular" : "Asignar"} a ${entry.displayName}`}
                disabled={!entry.assigned && locked} onClick={() => setTarget(entry)}>
                {entry.assigned ? <UserRoundMinus aria-hidden="true" /> : <UserRoundPlus aria-hidden="true" />}
                {entry.assigned ? "Desvincular" : "Asignar"}
              </button>
            )}
          </li>
        ))}
      </ul>
      {target && family && (
        <ActionDialog title={target.assigned ? "Desvincular tutor" : "Asignar tutor"} organization={tenantName} danger={target.assigned}
          action={target.assigned ? "Desvincular" : "Asignar"} onClose={() => setTarget(null)} onSubmit={confirm} onDenied={onDenied}>
          <p><strong>{target.displayName}</strong> {target.assigned ? "perderá el acceso a" : "tendrá acceso a"} <strong>{family.name}</strong>.</p>
          {target.assigned && <p>Su cuenta y las demás asignaciones se conservarán.</p>}
        </ActionDialog>
      )}
    </div>
  );
}
