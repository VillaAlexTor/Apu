"use client";

import dynamic from "next/dynamic";
import { useState } from "react";
import { APIError, type Geofence, type LocationPage, type LocationPoint, type ZoneInput } from "@/lib/api";
import type { AtlasState } from "./atlas";
import "./location-map.css";

const Chart = dynamic(() => import("./location-chart"), {
  ssr: false,
  loading: () => <p role="status">Preparando el mapa…</p>,
});

const clock = new Intl.DateTimeFormat("es-BO", {
  timeZone: "America/La_Paz", dateStyle: "medium", timeStyle: "medium", hourCycle: "h23",
});
const accuracy = new Intl.NumberFormat("es-BO", { maximumFractionDigits: 1 });

type Props = {
  items: LocationPoint[];
  latest?: LocationPage["latest"];
  day?: string;
  more?: () => void;
  loading: boolean;
  fences?: Geofence[];
  events?: LocationPage["events"];
  editZone?: (input: ZoneInput | string) => Promise<void>;
  locked?: boolean;
};

export function LocationMap({ items, latest, day, more, loading, fences = [], events = [], editZone, locked }: Props) {
  const [selected, select] = useState<string | null>(null);
  const [layer, setLayer] = useState<AtlasState>("loading");
  const [radius, preview] = useState<number | null>(null);
  const [removing, remove] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [feedback, setFeedback] = useState("");
  const pinned = items.find((item) => item.event_id === selected);
  const point = pinned ?? items[0];
  const editing = radius !== null && !!pinned;
  const date = day?.split("-").reverse().join("/");
  const empty = date ? `No hay ubicaciones disponibles para el ${date}.` : "No hay ubicaciones disponibles en el período autorizado.";
  if (!point && !fences.length) return <p role="status">{empty}</p>;
  function pick(id: string) {
    select(id);
    preview(null);
    setError("");
    setFeedback("");
  }
  async function save(input: ZoneInput | string) {
    if (!editZone || busy) return;
    setBusy(true);
    setError("");
    setFeedback("");
    try {
      await editZone(input);
      setFeedback(typeof input === "string" ? "Zona eliminada." : "Zona creada. El próximo punto fiable establecerá la posición inicial.");
      preview(null);
      remove(null);
    } catch (cause) {
      setError(cause instanceof APIError ? cause.message : "No se pudo guardar el cambio. Comprueba la conexión.");
    } finally {
      setBusy(false);
    }
  }
  return (
    <section className="location-map" aria-label="Ubicación del teléfono">
      {point ? <>
      <h3>{date ? `Ubicación del ${date}` : point === items[0] ? "Última ubicación" : "Ubicación anterior"}</h3>
      <p className="fix-time">
        <time dateTime={point.captured_at}>{clock.format(new Date(point.captured_at))}</time>
        <span>Precisión de {accuracy.format(point.accuracy_m)} m</span>
      </p>
      {latest && point === items[0] && (
        <p className="sync-note" role="status">
          {!date && latest.stale && <strong>Han pasado al menos cinco minutos desde la última captura. </strong>}
          Recibida el <time dateTime={latest.receivedAt}>{clock.format(new Date(latest.receivedAt))}</time> · Bolivia
        </p>
      )}
      <figure>
        {Math.abs(point.latitude) <= 85.05112878 ? (
          <Chart point={point} items={items} onSelect={pick} onLayer={setLayer} fences={fences} radius={editing ? radius : null} />
        ) : <p>Esta latitud está fuera de la proyección del mapa.</p>}
        <figcaption>
          <span>{point.latitude.toFixed(5)}°, {point.longitude.toFixed(5)}°</span>
          {layer === "streets" ? (
            <a href="https://www.openstreetmap.org/copyright" target="_blank" rel="noreferrer">© OpenStreetMap contributors</a>
          ) : <span>{layer === "loading" && Math.abs(point.latitude) <= 85.05112878 ? "Preparando cartografía…" : "Cuadrícula local sin calles"}</span>}
        </figcaption>
      </figure>
      </> : <p role="status">{empty}</p>}
      {(items.length > 1 || more) && (
        <details>
          <summary>Historial de ubicaciones ({items.length})</summary>
          <ol>
            {items.map((item) => (
              <li key={item.event_id}>
                <button type="button" aria-pressed={point.event_id === item.event_id}
                  onClick={() => pick(item.event_id)}>
                  <time dateTime={item.captured_at}>{clock.format(new Date(item.captured_at))}</time>
                  <span>± {accuracy.format(item.accuracy_m)} m</span>
                </button>
              </li>
            ))}
          </ol>
          {more && <button type="button" className="admin-button" onClick={more} disabled={loading}>
            {loading ? "Cargando…" : "Ver ubicaciones anteriores"}
          </button>}
        </details>
      )}
      {editZone && <div className="zone-tools">
        <div className="zone-heading">
          <h4>Zonas de aviso</h4>
          {point && !editing && !locked && <button className="device-retry" type="button"
            disabled={busy} onClick={() => { pick(point.event_id); preview(250); remove(null); }}>Crear zona aquí</button>}
        </div>
        {radius !== null && !pinned && <p role="status">El punto elegido ya no está disponible. Selecciona otro para crear la zona.</p>}
        {!fences.length && radius === null && <p>Cuando el teléfono entre o salga de una zona, el aviso aparecerá aquí.</p>}
        {point && editing && !locked && <form className="zone-form" onSubmit={(event) => {
          event.preventDefault();
          const values = new FormData(event.currentTarget);
          void save({ name: String(values.get("name")).trim(), radius, eventId: point.event_id });
        }}>
          <p>La zona tendrá su centro en la ubicación seleccionada del {clock.format(new Date(point.captured_at))}.</p>
          <label>Nombre de la zona
            <input required name="name" maxLength={60} pattern=".*\S.*" autoComplete="off" disabled={busy} />
          </label>
          <label>Radio de la zona · {radius} m
            <input type="range" min={100} max={5000} step={50} value={radius} disabled={busy}
              onChange={(event) => preview(Number(event.target.value))} />
          </label>
          <div>
            <button className="admin-button" type="submit" disabled={busy || loading}>Guardar zona</button>
            <button className="device-retry" type="button" disabled={busy} onClick={() => { preview(null); setError(""); }}>Cancelar</button>
          </div>
        </form>}
        {fences.map((zone) => (
          <div className="zone-row" key={zone.id}>
            <span><strong>{zone.name}</strong> · {zone.radius} m</span>
            {removing !== zone.id ? (
              <button type="button" className="device-retry" disabled={busy} aria-label={`Eliminar zona ${zone.name}`}
                onClick={() => { remove(zone.id); preview(null); setFeedback(""); }}>Eliminar</button>
            ) : <div>
              <span>Se borrarán también sus avisos.</span>
              <button type="button" className="device-retry" disabled={busy} onClick={() => save(zone.id)}>Confirmar eliminación</button>
              <button type="button" className="device-retry" disabled={busy} onClick={() => remove(null)}>Volver</button>
            </div>}
          </div>
        ))}
        {error && <p role="alert">{error}</p>}
        {feedback && <p role="status">{feedback}</p>}
        {!!events.length && <div className="zone-events" aria-live="polite">
          <h4>{date ? "Avisos del día" : "Avisos recientes"}</h4>
          {events.map((event) => (
            <div key={event.id}>
              <span>{event.type === "geofence.entered" ? "Entrada en" : "Salida de"} {fences.find((zone) => zone.id === event.geofenceId)?.name}</span>
              <time dateTime={event.occurredAt}>{clock.format(new Date(event.occurredAt))}</time>
            </div>
          ))}
        </div>}
      </div>}
    </section>
  );
}
