"use client";

import { useEffect, useId, useState } from "react";
import { CalendarClock, ChevronDown, Copy } from "lucide-react";
import { parseTime, restIntervals, timingCode } from "@/lib/limit-rule";
import { type ProposalProps, ProposalDelivery } from "./proposal-delivery";
import "./limit-planner.css";

const weekdays = ["Lunes", "Martes", "Miércoles", "Jueves", "Viernes", "Sábado", "Domingo"];

export function LimitPlanner(props: ProposalProps) {
  const [open, setOpen] = useState(false);
  const id = useId();
  useEffect(() => {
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
  return (
    <section className="device-usage limit-planner" aria-label="Límites y horarios">
      <h4>
        <button className="usage-toggle" type="button" onClick={() => setOpen(!open)} aria-expanded={open} aria-controls={id}>
          <CalendarClock aria-hidden="true" />Límites y horarios<ChevronDown aria-hidden="true" />
        </button>
      </h4>
      <div hidden={!open} id={id}>{open && <TimingForm {...props} />}</div>
    </section>
  );
}

function TimingForm(props: ProposalProps) {
  const [minutes, setMinutes] = useState("60");
  const [days, setDays] = useState(127);
  const [daily, setDaily] = useState(true);
  const [scheduled, setScheduled] = useState(true);
  const [from, setFrom] = useState("22:00");
  const [to, setTo] = useState("06:00");
  const start = parseTime(from);
  const end = parseTime(to);
  const rest = scheduled && start !== null && end !== null && start !== end ? { start, end } : null;
  const validMinutes = /^[1-9]\d{0,3}$/.test(minutes) && Number(minutes) <= 1440;
  const issue = !daily && !scheduled ? "Activa el límite diario o el descanso." :
    !days ? "Selecciona al menos un día." :
    daily && !validMinutes ? "Indica entre 1 y 1440 minutos." :
    scheduled && !rest ? "Elige una hora de inicio y otra distinta para el final." : "";
  const code = issue ? null : timingCode({ minutes: daily ? Number(minutes) : null, days, rest });
  const daysLabel = days === 127 ? "Todos los días" : days === 31 ? "Lunes a viernes" :
    days === 96 ? "Sábado y domingo" : weekdays.filter((_, i) => days & (1 << i)).map(d => d.slice(0, 3)).join(", ");
  return (
    <>
      <p>Prepara una propuesta en hora de Bolivia. En el teléfono se elige la aplicación y se confirma la regla.</p>
      <div className="limit-layout">
        <div className="limit-settings">
          <label className="limit-check">
            <input type="checkbox" checked={daily} onChange={e => setDaily(e.target.checked)} />
            Límite diario por aplicación
          </label>
          {daily && <label className="admin-field">Minutos al día
            <input type="text" inputMode="numeric" maxLength={4} value={minutes} aria-invalid={!validMinutes}
              onChange={e => setMinutes(e.target.value)} />
          </label>}
          <label className="limit-check">
            <input type="checkbox" checked={scheduled} onChange={e => setScheduled(e.target.checked)} />
            Horario de descanso
          </label>
          {scheduled && <div className="limit-times">
            <label className="admin-field">Desde<input type="time" value={from} onChange={e => setFrom(e.target.value)} /></label>
            <label className="admin-field">Hasta<input type="time" value={to} onChange={e => setTo(e.target.value)} /></label>
          </div>}
          {rest && rest.start > rest.end && <p>El descanso termina al día siguiente.</p>}
          <fieldset>
            <legend>Días de aplicación</legend>
            <div className="limit-weekdays">
              {weekdays.map((name, day) => (
                <button key={name} type="button" aria-label={name} aria-pressed={!!(days & (1 << day))}
                  onClick={() => setDays(d => d ^ (1 << day))}>{name.slice(0, 3)}</button>
              ))}
            </div>
          </fieldset>
          <div className="limit-presets">
            <button type="button" onClick={() => setDays(31)}>Entre semana</button>
            <button type="button" onClick={() => setDays(96)}>Fin de semana</button>
            <button type="button" onClick={() => setDays(127)}>Todos</button>
          </div>
        </div>
        <div className="limit-preview">
          <h5>Propuesta semanal</h5>
          {issue && <p role="alert">{issue}</p>}
          {code && (
            <>
              <p>{daysLabel}{daily && ` · ${minutes} min al día`}</p>
              {rest && (
                <figure>
                  <figcaption>Descanso de {from} a {to}{rest.start > rest.end && " del día siguiente"}</figcaption>
                  <div className="limit-chart" aria-hidden="true">
                    {weekdays.map((name, day) => (
                      <div key={name}>
                        <span>{name.slice(0, 3)}</span>
                        <div>{restIntervals(days, day, rest).map(([a, b]) => (
                          <i key={a} style={{ left: `${a / 14.4}%`, width: `${(b - a) / 14.4}%` }} />
                        ))}</div>
                      </div>
                    ))}
                    <div><span /><div className="limit-axis"><span>00</span><span>06</span><span>12</span><span>18</span><span>24</span></div></div>
                  </div>
                </figure>
              )}
              <Code key={code} value={code} />
            </>
          )}
        </div>
      </div>
      <ProposalDelivery {...props} code={code} />
      <p>En APU Familia abre <strong>Tiempo de uso → Límites y horarios</strong>. Elige una aplicación{!daily && " o un descanso general"} y pulsa <strong>Usar código de horario</strong>. Escribe el código o pulsa <strong>Consultar propuesta familiar</strong>. Revisa y guarda la regla.</p>
      <p>Enviar una propuesta no activa bloqueos. En un teléfono personal puedes usar los avisos de APU o los temporizadores de Bienestar digital. En el laboratorio administrado, elige las aplicaciones y confirma el bloqueo en el propio dispositivo.</p>
    </>
  );
}

function Code({ value }: { value: string }) {
  const [feedback, setFeedback] = useState("");
  async function copy() {
    try {
      await navigator.clipboard.writeText(value);
      setFeedback("Código copiado.");
    } catch {
      setFeedback("Selecciona y copia el código manualmente.");
    }
  }
  return (
    <div className="limit-code">
      <h6>Código de horario</h6>
      <output aria-label="Código de horario">{value}</output>
      <button className="admin-button" type="button" onClick={copy}><Copy aria-hidden="true" />Copiar código</button>
      <p role="status">{feedback}</p>
    </div>
  );
}
