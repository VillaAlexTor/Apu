"use client";

import { MapPin, RefreshCw } from "lucide-react";
import { useCallback, useEffect, useRef, useState } from "react";
import {
  APIError, createZone, getLocations, removeZone, requestLocation, stopLocation, watchLocation,
  type Family, type FamilyDevice, type LocationPage, type ZoneInput,
} from "@/lib/api";
import { errorMessage } from "./family-controls";
import { LocationMap } from "./location-map";

type Props = {
  devices: FamilyDevice[];
  family: Family;
  locked?: boolean;
  reload: () => void;
  onDenied: (error: unknown) => boolean;
};

export function DeviceLocations({ devices, family, locked, reload, onDenied }: Props) {
  const [chosen, choose] = useState("");
  const [pending, setPending] = useState(false);
  const [error, setError] = useState("");
  const [stoppingId, setStoppingId] = useState("");
  const [revision, updateHistory] = useState(0);
  const available = devices.filter((item) => item.location);
  const device = available.find((item) => item.id === chosen) ??
    available.find((item) => item.location?.state === "active") ?? available[0];
  const consent = device?.location;
  const state = consent?.state;
  const watchedId = device?.id;

  // The socket only signals that something changed. All state, including
  // coordinates, comes from a newly authorized HTTP request.
  useEffect(() => {
    if (!consent?.id || !watchedId || state === "paused") return;
    let socket: WebSocket | undefined;
    let reconnect: number | undefined;
    let debounce: number | undefined;
    let disposed = false;
    const refresh = () => {
      if (disposed || document.hidden) return;
      reload();
      updateHistory((value) => value + 1);
    };
    const connect = () => {
      if (disposed || document.hidden || socket) return;
      try {
        const channel = watchLocation(family, watchedId);
        socket = channel;
        // An upload may have committed between the initial GET and the handshake.
        channel.onopen = () => { if (socket === channel) refresh(); };
        channel.onmessage = (event) => {
          if (channel !== socket || event.data !== "refresh" || debounce !== undefined) return;
          debounce = window.setTimeout(() => { debounce = undefined; refresh(); }, 300);
        };
        channel.onclose = (event) => {
          if (channel !== socket || disposed) return;
          socket = undefined;
          if (event.code === 1008) refresh();
          reconnect = window.setTimeout(connect, 15000);
        };
      } catch {
        // Periodic REST revalidation remains available if sockets are blocked.
        socket = undefined;
      }
    };
    const visibility = () => {
      if (document.hidden) {
        socket?.close();
        socket = undefined;
        window.clearTimeout(reconnect);
      } else {
        reload();
        connect();
      }
    };
    connect();
    // Expiry and plan changes may occur without a device event.
    const timer = window.setInterval(refresh, state === "pending" ? 8000 : 60000);
    document.addEventListener("visibilitychange", visibility);
    return () => {
      disposed = true;
      window.clearInterval(timer);
      window.clearTimeout(debounce);
      window.clearTimeout(reconnect);
      socket?.close();
      document.removeEventListener("visibilitychange", visibility);
    };
  }, [consent?.id, state, watchedId, family, reload]);

  if (!device || !consent) return null;
  const consentId = consent.id;
  const confirmStop = !!consentId && stoppingId === consentId;
  async function change() {
    if (pending) return;
    setPending(true);
    setError("");
    try {
      if (consentId) await stopLocation(family, device.id, consentId);
      else await requestLocation(family, device.id);
      setStoppingId("");
      choose(device.id);
      reload();
    } catch (cause) {
      if (!onDenied(cause)) {
        setError(errorMessage(cause));
        if (cause instanceof APIError && [404, 409].includes(cause.status)) reload();
      }
    } finally {
      setPending(false);
    }
  }
  return (
    <section className="device-location" aria-label="Ubicación">
      <div className="location-heading">
        <h3><MapPin aria-hidden="true" />Ubicación</h3>
        {available.length > 1 ? (
          <select aria-label="Teléfono del mapa" value={device.id} disabled={pending}
            onChange={(event) => { choose(event.target.value); setStoppingId(""); setError(""); }}>
            {available.map((item) => <option key={item.id} value={item.id}>{item.alias}</option>)}
          </select>
        ) : <strong>{device.alias}</strong>}
      </div>
      {state === "off" && (
        <>
          <p>El teléfono debe aceptar la solicitud y dar permiso antes de compartir su ubicación con esta familia.</p>
          <button className="admin-button" type="button" onClick={change} disabled={pending || locked}>
            {pending ? "Solicitando…" : "Solicitar ubicación"}
          </button>
        </>
      )}
      {state === "pending" && <p role="status">Esperando que se acepte la solicitud en el teléfono. Abre APU y pulsa «Comprobar vínculo».</p>}
      {state === "paused" && <p>El envío de ubicaciones está en pausa.</p>}
      {state === "active" && consentId && !confirmStop && (
        <LocationHistory key={consentId} family={family} deviceId={device.id} consentId={consentId} revision={revision}
          zones={consent.geofences} locked={locked} onDenied={onDenied} reload={reload} />
      )}
      {consentId && (confirmStop ? (
        <div className="location-confirm">
          <p>Se cerrará el acceso al historial de {device.alias}. Para volver a compartir, el teléfono tendrá que dar permiso otra vez.</p>
          <button className="admin-button" type="button" disabled={pending} onClick={change}>Confirmar y detener</button>
          <button className="device-retry" type="button" disabled={pending} onClick={() => setStoppingId("")}>Volver</button>
        </div>
      ) : (
        <button className="device-retry location-stop" type="button" disabled={pending}
          onClick={state === "pending" ? change : () => setStoppingId(consentId)}>
          {state === "pending" ? "Cancelar solicitud" : "Detener ubicación"}
        </button>
      ))}
      {error && <p role="alert">{error}</p>}
    </section>
  );
}

type HistoryProps = Pick<Props, "family" | "reload" | "onDenied" | "locked"> & {
  deviceId: string; consentId: string; revision: number; zones: boolean;
};

// Reuse the older pages only when the latest response overlaps them. If
// several pages arrived while disconnected, start again at the server cursor.
function mergeHistory(previous: LocationPage | null, result: LocationPage, older: boolean): LocationPage {
  if (!previous || previous.consentId !== result.consentId) return result;
  const cutoff = Date.parse(result.retainedAfter);
  const retained = previous.items.filter((item) => Date.parse(item.captured_at) > cutoff);
  if (older) {
    return {
      ...previous, next_cursor: result.next_cursor, retainedAfter: result.retainedAfter,
      events: previous.events?.filter((item) => Date.parse(item.occurredAt) > cutoff),
      items: [...retained, ...result.items],
    };
  }
  if (!result.next_cursor) return result;
  const boundary = result.next_cursor.event_id;
  const index = retained.findIndex((item) => item.event_id === boundary);
  if (index < 0) return result;
  return { ...result, items: [...result.items, ...retained.slice(index + 1)], next_cursor: previous.next_cursor };
}

function LocationHistory(props: HistoryProps) {
  const [day, setDay] = useState("");
  return (
    <>
      <form className="location-day" aria-label="Filtrar historial por fecha" onSubmit={(event) => {
        event.preventDefault();
        setDay(String(new FormData(event.currentTarget).get("day") ?? ""));
      }}>
        <label>Fecha en Bolivia
          <input key={day} type="date" name="day" defaultValue={day} required />
        </label>
        <button className="admin-button" type="submit">Ver día</button>
        {day && <button type="reset" className="device-retry" onClick={() => setDay("")}>Ver todo</button>}
      </form>
      <HistoryResults key={day} {...props} day={day} />
    </>
  );
}

function HistoryResults({ family, deviceId, consentId, revision, reload, onDenied, zones, locked, day }: HistoryProps & { day: string }) {
  const [page, setPage] = useState<LocationPage | null>(null);
  const [error, setError] = useState("");
  const [loading, setLoading] = useState(true);
  const current = useRef<AbortController | null>(null);

  const load = useCallback(async (cursor?: LocationPage["next_cursor"]) => {
    current.current?.abort();
    const controller = new AbortController();
    current.current = controller;
    setLoading(true);
    setError("");
    try {
      const result = await getLocations(family, deviceId, controller.signal, cursor, day);
      if (controller.signal.aborted) return;
      if (result.consentId !== consentId) {
        setPage(null);
        reload();
        return;
      }
      setPage((previous) => mergeHistory(previous, result, !!cursor));
    } catch (cause) {
      if (controller.signal.aborted) return;
      setPage(null);
      if (cause instanceof APIError && cause.status === 404) reload();
      else if (!onDenied(cause)) setError(errorMessage(cause));
    } finally {
      if (!controller.signal.aborted) setLoading(false);
    }
  }, [family, deviceId, consentId, reload, onDenied, day]);

  useEffect(() => {
    const clear = () => {
      current.current?.abort();
      setPage(null);
      setLoading(true);
    };
    const sync = () => {
      if (document.hidden) clear();
      else void load();
    };
    document.addEventListener("visibilitychange", sync);
    window.addEventListener("pagehide", clear);
    window.addEventListener("pageshow", sync);
    const first = window.setTimeout(sync, 0);
    return () => {
      window.clearTimeout(first);
      document.removeEventListener("visibilitychange", sync);
      window.removeEventListener("pagehide", clear);
      window.removeEventListener("pageshow", sync);
      current.current?.abort();
    };
  }, [load, revision]);

  async function editZone(input: ZoneInput | string) {
    try {
      if (typeof input === "string") await removeZone(family, deviceId, consentId, input);
      else await createZone(family, deviceId, consentId, input);
      if (!document.hidden) await load();
    } catch (cause) {
      if (cause instanceof APIError && [401, 403, 404].includes(cause.status)) {
        setPage(null);
        if (!onDenied(cause)) reload();
      }
      throw cause;
    }
  }

  return (
    <>
      {!page && loading && <p role="status">Consultando la última ubicación…</p>}
      {error && <p role="alert">{error}</p>}
      {page && <LocationMap day={day} items={page.items} latest={page.latest} loading={loading} events={page.events} fences={page.geofences}
        editZone={zones ? editZone : undefined} locked={locked}
        more={page.next_cursor ? () => load(page.next_cursor) : undefined} />}
      <button type="button" className="admin-button location-refresh" disabled={loading} onClick={() => load()}>
        <RefreshCw aria-hidden="true" />Actualizar ubicación
      </button>
    </>
  );
}
