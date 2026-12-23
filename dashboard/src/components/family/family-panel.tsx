"use client";

import { Building2, ChevronDown, House, KeyRound, LogOut, Settings2 } from "lucide-react";
import Link from "next/link";
import { useState, type ReactNode } from "react";
import { APIError, logout, type Membership } from "@/lib/api";
import { errorMessage } from "./family-controls";
import "./family-panel.css";

type Props = {
  name: string;
  organizations: Membership[];
  otherPanel?: "/admin" | "/familia";
  children: (organization: Membership | undefined) => ReactNode;
};

export function FamilyPanel({ name, organizations, otherPanel, children }: Props) {
  const [tenantId, setTenantId] = useState(organizations[0]?.tenantId);
  const [closing, setClosing] = useState(false);
  const [logoutError, setLogoutError] = useState("");
  const organization = organizations.find((entry) => entry.tenantId === tenantId) ?? organizations[0];

  async function signOut() {
    setClosing(true);
    setLogoutError("");
    try {
      await logout();
      window.location.replace("/");
    } catch (error) {
      if (error instanceof APIError && error.status === 401) window.location.replace("/");
      else {
        setLogoutError(errorMessage(error));
        setClosing(false);
      }
    }
  }

  return (
    <div className="client-admin">
      <header className="admin-top">
        <div className="admin-width">
          <div className="admin-brand">APU</div>
          {organization && (
            <div className="admin-org">
              <Building2 aria-hidden="true" />
              {organizations.length === 1 ? <strong>{organization.tenantName}</strong> : (
                <label>
                  <select aria-label="Organización" value={organization.tenantId} onChange={(event) => setTenantId(event.target.value)}>
                    {organizations.map((item) => <option key={item.tenantId} value={item.tenantId}>{item.tenantName}</option>)}
                  </select>
                  <ChevronDown aria-hidden="true" />
                </label>
              )}
            </div>
          )}
          <div className="admin-account">
            {/* A full navigation discards the previous role's hidden route and its data. */}
            {otherPanel && (
              <a className="panel-switch" href={otherPanel} aria-label={otherPanel === "/familia" ? "Mis familias" : "Administración"} title={otherPanel === "/familia" ? "Mis familias" : "Administración"}>
                {otherPanel === "/familia" ? <House aria-hidden="true" /> : <Settings2 aria-hidden="true" />}
                <span>{otherPanel === "/familia" ? "Mis familias" : "Administración"}</span>
              </a>
            )}
            <div><strong>{name}</strong><small>{organization?.role === "guardian" ? "Tutor" : organization?.role === "tenant_owner" ? "Propietario" : "Administración"}</small></div>
            <Link href="/seguridad" aria-label="Seguridad" title="Seguridad"><KeyRound aria-hidden="true" /></Link>
            <button onClick={signOut} disabled={closing} aria-label="Cerrar sesión" title="Cerrar sesión">
              <LogOut aria-hidden="true" /><span>{closing ? "Cerrando…" : "Cerrar sesión"}</span>
            </button>
          </div>
        </div>
      </header>
      <main className="admin-width">
        {logoutError && <p role="alert">{logoutError}</p>}
        {children(organization)}
      </main>
    </div>
  );
}
