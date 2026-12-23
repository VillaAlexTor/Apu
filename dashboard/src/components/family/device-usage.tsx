"use client";

import { ChevronDown, Clock3, RefreshCw } from "lucide-react";
import { useEffect, useId, useState } from "react";
import { APIError, getUsage, watchUsage, type Family, type FamilyDevice, type UsageHistory } from "@/lib/api";
import { errorMessage } from "./family-controls";
import "./device-usage.css";

type Props = {
  family: Family;
  devices: FamilyDevice[];
  onDenied: (error: unknown) => boolean;
  reload: () => void;
};

const sharedAt = new Intl.DateTimeFormat("es-BO", {
  timeZone: "America/La_Paz", day: "numeric", month: "short", hour: "2-digit", minute: "2-digit", hourCycle: "h23",
});
const weekday = new Intl.DateTimeFormat("es-BO", { timeZone: "UTC", day: "numeric", weekday: "short" });
const fullDate = new Intl.DateTimeFormat("es-BO", { timeZone: "UTC", day: "numeric", month: "long" });
const connections = { offline: "Sin red activa", validated: "Internet verificado", unverified: "Internet sin verificar" };
const duration = (minutes: number) => minutes < 60 ? `${minutes} min` :
  `${Math.floor(minutes / 60)} h${minutes % 60 ? ` ${minutes % 60} min` : ""}`;

export function DeviceUsage({ family, devices, onDenied, reload }: Props) {
  const [open, setOpen] = useState(false);
  const [chosen, choose] = useState("");
  const id = useId();
  const options = devices.filter((item) => item.usage?.available);
  const device = options.find((item) => item.id === chosen);

  useEffect(() => {
    // An offline page cannot revalidate consent. Require a fresh read on return.
    const close = () => setOpen(false);
    const hide = () => { if (document.hidden) close(); };
    document.addEventListener("visibilitychange", hide);
    window.addEventListener("offline", close);
    window.addEventListener("pagehide", close);
    return () => {
      document.removeEventListener("visibilitychange", hide);
      window.removeEventListener("offline", close);
      window.removeEventListener("pagehide", close);
    };
  }, []);

  if (!options.length) return null;
  const toggle = () => {
    if (!open) choose(options.length === 1 ? options[0].id : "");
    setOpen(!open);
  };
  return (
    <section className="device-usage" aria-label="Informes de tiempo de uso">
      <h4>
        <button className="usage-toggle" type="button" onClick={toggle} aria-expanded={open} aria-controls={id}>
          <Clock3 aria-hidden="true" />Tiempo de uso<ChevronDown aria-hidden="true" />
        </button>
      </h4>
      <div id={id} hidden={!open}>
        {open && (
          <>
            {options.length > 1 || !device ? (
              <label className="admin-field">Dispositivo del informe
                <select value={device?.id ?? ""} onChange={(event) => choose(event.target.value)}>
                  <option value="">Elige un dispositivo</option>
                  {options.map((item, index) => (
                    <option key={item.id} value={item.id}>
                      {item.alias}{options.some((other) => other.id !== item.id && other.alias === item.alias) &&
                        ` · ${sharedAt.format(Date.parse(item.pairedAt))} (${index + 1})`}
                    </option>
                  ))}
                </select>
              </label>
            ) : <p className="usage-device">{device.alias}</p>}
            {device && <Reports key={device.id} family={family} deviceId={device.id} onDenied={onDenied} reload={reload} />}
          </>
        )}
      </div>
    </section>
  );
}

function Reports({ family, deviceId, onDenied, reload }: Omit<Props, "devices"> & { deviceId: string }) {
  const [history, setHistory] = useState<UsageHistory | null>(null);
  const [failure, setFailure] = useState("");
  const [version, update] = useState(0);

  useEffect(() => {
    let request: AbortController | undefined;
    let socket: WebSocket | undefined;
    let stopped = false;
    let timer: number;
    let reconnect: number;
    async function load() {
      if (stopped || document.hidden) return;
      window.clearTimeout(timer);
      request?.abort();
      request = new AbortController();
      const { signal } = request;
      try {
        const page = await getUsage(family, deviceId, signal);
        if (signal.aborted) return;
        setHistory(page);
        setFailure("");
        // Withdrawal and loss of access can happen while this view is open.
        timer = window.setTimeout(load, 60_000);
      } catch (cause) {
        if (signal.aborted) return;
        setHistory(null);
        if (cause instanceof APIError && [401, 403, 404, 429].includes(cause.status)) {
          stopped = true;
          socket?.close();
          window.clearTimeout(reconnect);
        }
        if (cause instanceof APIError && cause.status === 404) {
          setFailure("Este dispositivo ya no está disponible.");
          reload();
        } else if (!onDenied(cause)) setFailure(errorMessage(cause));
      }
    }
    function invalidate() {
      if (stopped) return;
      // Never retain the old preview while rechecking a possible withdrawal.
      request?.abort();
      setHistory(null);
      window.clearTimeout(timer);
      timer = window.setTimeout(load, 100);
    }
    function connect() {
      if (stopped || document.hidden) return;
      try {
        socket = watchUsage(family, deviceId);
        socket.onopen = () => { void load(); };
        socket.onmessage = (event) => { if (event.data === "refresh") invalidate(); };
        socket.onclose = (event) => {
          if (stopped) return;
          if (event.code === 1008) invalidate();
          reconnect = window.setTimeout(connect, 15_000);
        };
      } catch {
        // HTTP plus periodic revalidation still works when sockets are blocked.
      }
    }
    timer = window.setTimeout(load, 500);
    connect();
    return () => {
      stopped = true;
      request?.abort();
      socket?.close();
      window.clearTimeout(timer);
      window.clearTimeout(reconnect);
    };
  }, [family, deviceId, onDenied, reload, version]);

  return (
    <>
      <div className="usage-heading">
        <p>Últimos 7 días · Hora de Bolivia</p>
        <button type="button" className="admin-button" disabled={!history && !failure} onClick={() => {
          setHistory(null);
          setFailure("");
          update((v) => v + 1);
        }}><RefreshCw aria-hidden="true" />Actualizar informes</button>
      </div>
      {failure ? <p role="alert">{failure}</p> : !history ? <p role="status">Consultando informes…</p> :
        history.days.length === 0 ? (
          <p role="status">Sin informes compartidos. Desde Tiempo de uso en el teléfono se puede revisar y enviar un día a la vez.</p>
        ) : <Week history={history} />}
    </>
  );
}

function Week({ history }: { history: UsageHistory }) {
  const [chosen, select] = useState("");
  const current = history.days.find((day) => day.day === chosen) ?? history.days[0];
  const state = current.snapshot;
  const minutes = history.days.reduce((sum, day) => sum + day.minutes, 0);
  const coverage = history.days.length;
  const longest = Math.max(1, ...history.days.map((day) => day.minutes));
  const today = Date.parse(history.today + "T00:00:00Z");
  const calendar = Array.from({ length: 7 }, (_, i) => {
    const date = new Date(today - i * 86400000);
    const day = date.toISOString().slice(0, 10);
    const report = history.days.find((entry) => entry.day === day);
    return { day, label: i === 0 ? "Hoy" : i === 1 ? "Ayer" : weekday.format(date), report };
  });
  return (
    <>
      <p className="usage-total">
        <strong>{duration(minutes)} en {coverage} de 7 días</strong>
        {coverage < 7 ? "Solo se suman los días compartidos." : "Suma de los informes de la semana."}
      </p>
      <div className="usage-week">
        <ol aria-label="Pantalla activa por día">
          {calendar.map(({ day, label, report }) => (
            <li key={day}>
              {report ? (
                <button type="button" aria-pressed={current.day === day} onClick={() => select(day)}>
                  <time dateTime={day}>{label}</time>
                  <span className="usage-bar" aria-hidden="true"><span style={{ width: `${report.minutes / longest * 100}%` }} /></span>
                  <strong>{duration(report.minutes)}</strong>
                </button>
              ) : (
                <span><time dateTime={day}>{label}</time><span>Sin informe</span></span>
              )}
            </li>
          ))}
        </ol>
        <div className="usage-detail" aria-live="polite">
          <h5>Pantalla activa el {fullDate.format(new Date(current.day + "T00:00:00Z"))}</h5>
          <p>Enviado el <time dateTime={current.sharedAt}>{sharedAt.format(Date.parse(current.sharedAt))}</time></p>
          {current.partial && <p><strong>Registro parcial.</strong> Faltan intervalos en el teléfono.</p>}
          {current.apps.length ? (
            <>
              <h6>Aplicaciones compartidas</h6>
              <dl>{current.apps.map((app) => (
                <div key={app.name}><dt><bdi>{app.name}</bdi></dt><dd>{duration(app.minutes)}</dd></div>
              ))}</dl>
              <p>Los tiempos de las aplicaciones pueden coincidir o cubrir solo parte del día.</p>
            </>
          ) : <p>{state ? "No se compartieron aplicaciones." : "Se compartió solo el total del día."}</p>}
          {state && (
            <>
              <h6>Estado del teléfono el <time dateTime={state.observedAt}>{sharedAt.format(Date.parse(state.observedAt))}</time></h6>
              <dl>
                <div><dt>Batería</dt><dd>{state.batteryPercent} % · {state.charging ? "Cargando" : "Sin cargar"}</dd></div>
                <div><dt>Conexión</dt><dd>{connections[state.internet]}</dd></div>
              </dl>
            </>
          )}
        </div>
      </div>
      <p>La estimación incluye la pantalla activa aunque esté bloqueada. Cada informe cubre el día hasta que se preparó en el teléfono.</p>
    </>
  );
}
