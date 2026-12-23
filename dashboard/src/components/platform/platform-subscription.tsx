"use client";

import { useState, type ReactNode } from "react";
import { Search } from "lucide-react";
import type { TenantRecord } from "@/lib/api";
import { SubscriptionPanel } from "@/components/subscription/subscription-panel";
import { useSubscription } from "@/components/subscription/use-subscription";

type Props = {
  tenants: TenantRecord[];
  query: string;
  setQuery: (value: string) => void;
  onChanged: () => void;
  children: ReactNode;
};

export function PlatformSubscription({ tenants, query, setQuery, onChanged, children }: Props) {
  const [selection, setSelection] = useState("");
  const tenant = tenants.find((item) => item.id === selection) ?? tenants[0];

  return (
    <>
      <div className="plan-filters">
        <label className="platform-search">
          <Search aria-hidden="true" />
          <input type="search" value={query} onChange={(event) => setQuery(event.target.value)}
            placeholder="Buscar organización" aria-label="Buscar organización" />
        </label>
        {tenant && <label className="plan-picker">Organización
          <select value={tenant.id} onChange={(event) => setSelection(event.target.value)}>
            {tenants.map((item) => <option key={item.id} value={item.id}>{item.name} · {item.slug}</option>)}
          </select>
        </label>}
      </div>
      {!tenant ? <p role="status">No hay organizaciones que coincidan con la búsqueda.</p> : (
        <>
          {tenant.status !== "active" && <p className="plan-warning">La organización está inactiva. Cambiar su plan no restablece el acceso.</p>}
          <div className="plan-layout">
            <SelectedPlan key={tenant.id} tenant={tenant} onChanged={onChanged} />
            {children}
          </div>
        </>
      )}
    </>
  );
}

function SelectedPlan({ tenant, onChanged }: { tenant: TenantRecord; onChanged: () => void }) {
  const state = useSubscription(tenant.id, true);
  return <SubscriptionPanel name={tenant.name} state={state} platform onChanged={onChanged} />;
}
