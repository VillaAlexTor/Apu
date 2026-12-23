"use client";

import { ChevronRight, House, Search } from "lucide-react";
import { APIError, type Family } from "@/lib/api";

export function matchesName(name: string, query: string) {
  const normalize = (text: string) => text.toLocaleLowerCase("es").normalize("NFD").replace(/\p{M}/gu, "");
  return normalize(name).includes(normalize(query.trim()));
}

export function SearchField({ label, value, onChange }: {
  label: string;
  value: string;
  onChange: (query: string) => void;
}) {
  return (
    <label className="admin-search">
      <Search aria-hidden="true" />
      <input type="search" aria-label={label} placeholder={label} value={value} onChange={(event) => onChange(event.target.value)} />
    </label>
  );
}

export function errorMessage(error: unknown) {
  if (error instanceof APIError) return error.message;
  return "No pudimos comunicarnos con el servidor. Revisa tu conexión e inténtalo de nuevo.";
}

export function LoadError({ message, retry }: { message: string; retry: () => void }) {
  return (
    <div className="admin-state" role="alert">
      <p>{message}</p>
      <button className="admin-button" onClick={retry}>Reintentar</button>
    </div>
  );
}

const formatDate = new Intl.DateTimeFormat("es-BO", { dateStyle: "medium", timeZone: "America/La_Paz" });

type ListProps = {
  title: string;
  empty: string;
  items: Family[];
  total: number;
  selectedId?: string;
  query: string;
  onQuery: (query: string) => void;
  onSelect: (id: string) => void;
};

export function FamilyList({ title, empty, items, total, selectedId, query, onQuery, onSelect }: ListProps) {
  return (
    <section className="admin-families" aria-label="Familias">
      <h2>{title} <span className="admin-count">{total}</span></h2>
      {total > 0 ? (
        <>
          <SearchField label="Buscar familia" value={query} onChange={onQuery} />
          <ul>
            {items.map((item) => (
              <li key={item.id}>
                <button aria-pressed={item.id === selectedId} onClick={() => onSelect(item.id)}>
                  <House aria-hidden="true" />
                  <span>{item.name}<small>Alta del {formatDate.format(new Date(item.createdAt))}</small></span>
                  <ChevronRight aria-hidden="true" />
                </button>
              </li>
            ))}
          </ul>
          {!items.length && <p className="admin-hint">No hay familias con ese nombre.</p>}
        </>
      ) : <p className="admin-hint">{empty}</p>}
    </section>
  );
}
