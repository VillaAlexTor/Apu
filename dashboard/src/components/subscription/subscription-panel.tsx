"use client";

import { ChevronDown, CirclePause, CirclePlay, FlaskConical, RefreshCw } from "lucide-react";
import { useRef, useState, type FormEvent } from "react";
import { APIError, changeSubscription, type Plan, type SimulationRecord, type Subscription, type SubscriptionChange } from "@/lib/api";
import { errorMessage } from "@/components/family/family-controls";
import type { SubscriptionState } from "./use-subscription";
import "./subscription.css";

const dates = new Intl.DateTimeFormat("es-BO", { dateStyle: "medium", timeStyle: "short", hour12: false, timeZone: "America/La_Paz" });
const states = {
  trial: "En prueba", active: "Activa", past_due: "Pago pendiente",
  suspended: "Suspendida", cancelled: "Cancelada", terminated: "Finalizada",
};

function period(s: Subscription) {
  if (s.paused && s.status !== "terminated") return "El operador ha pausado el acceso.";
  if (s.access === "blocked") return "El periodo de acceso ha terminado.";
  if (s.access === "read_only" && s.graceUntil) return `Solo lectura hasta el ${dates.format(new Date(s.graceUntil))}.`;
  const end = dates.format(new Date(s.periodEnd));
  if (s.status === "past_due" && s.graceUntil) {
    return `Acceso completo hasta el ${end}. Después, solo lectura hasta el ${dates.format(new Date(s.graceUntil))}.`;
  }
  if (s.status === "cancelled") return `Sin renovación. Acceso hasta el ${end}.`;
  return `${s.status === "trial" ? "Vigente" : "Periodo simulado"} hasta el ${end}.`;
}

type Props = {
  state: SubscriptionState;
  name: string;
  platform?: boolean;
  onChanged?: () => void;
};

export function SubscriptionPanel({ state, name, platform = false, onChanged }: Props) {
  const { snapshot: s, failure, refresh } = state;
  if (!s) return (
    <div className="plan-loading" role={failure ? "alert" : "status"}>
      {failure || "Consultando el plan…"}
      {failure && <button type="button" onClick={refresh}>Reintentar</button>}
    </div>
  );

  const content = <PlanDetail key={s.tenantId} state={state} snapshot={s} name={name} platform={platform} onChanged={onChanged} />;
  if (platform) return <section className="plan-sheet" aria-label="Suscripción de la organización">{content}</section>;

  return (
    <details className="plan-sheet plan-summary">
      <summary>
        <strong>Plan {s.plan.name}</strong>
        <span>{states[s.status]}</span>
        <span>{s.usage.families} de {s.plan.families} {s.plan.families === 1 ? "familia" : "familias"}</span>
        <span className="plan-toggle"><span>Ver plan</span><span>Ocultar plan</span> <ChevronDown aria-hidden="true" /></span>
      </summary>
      {content}
    </details>
  );
}

type Action = SubscriptionChange["action"];

function PlanDetail({ state, snapshot: s, name, platform, onChanged }: Props & { snapshot: Subscription }) {
  const [action, setAction] = useState<Action | null>(null);
  const [target, setTarget] = useState(s.plan);
  const [message, setMessage] = useState("");
  const [error, setError] = useState("");
  const [pending, setPending] = useState(false);
  const eventId = useRef("");
  const isFinal = s.status === "terminated";
  const canEdit = platform && !isFinal && s.status !== "cancelled" && !s.paused;
  const titles = {
    change_plan: `Cambiar a ${target.name}`, pause: "Pausar acceso", resume: "Reanudar acceso",
    simulate: "Simular pago", cancel: "Cancelar renovación",
  };
  const impact = {
    change_plan: "Los nuevos límites se aplicarán de inmediato. Se conservan las fechas del periodo.",
    pause: "Los tutores perderán el acceso y se bloquearán las altas. La fecha de vencimiento se mantiene.",
    resume: "Se quitará la pausa. El acceso dependerá de la vigencia del periodo.",
    simulate: "Esta prueba modifica el estado de la suscripción. No genera ningún cobro.",
    cancel: `El acceso finalizará el ${dates.format(new Date(s.periodEnd))}. Esta acción no se puede deshacer.`,
  };

  function start(next: Action, plan = s.plan) {
    setError("");
    setMessage("");
    setTarget(plan);
    setAction(next);
    if (next === "simulate") eventId.current = crypto.randomUUID();
  }

  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (pending || !action) return;
    const data = new FormData(event.currentTarget);
    const change: SubscriptionChange = action === "simulate" ? {
      action, eventId: eventId.current, amountMinor: Number(data.get("amountMinor")),
      currency: String(data.get("currency")).toUpperCase(),
      outcome: data.get("outcome") === "failed" ? "failed" : "approved",
    } : action === "change_plan" ? { action, planCode: target.code } : { action };
    setPending(true);
    setError("");
    try {
      const updated = await changeSubscription(s, change, String(data.get("currentPassword")));
      state.setSnapshot(updated);
      setMessage(change.action === "simulate" ? "Simulación registrada. No se realizó ningún cobro." :
        change.action === "cancel" ? "Renovación cancelada." : "Suscripción actualizada.");
      setAction(null);
      onChanged?.();
    } catch (cause) {
      if (cause instanceof APIError && cause.status === 401 && cause.code !== "current_password_invalid") window.location.replace("/");
      setError(errorMessage(cause));
    } finally {
      setPending(false);
    }
  }

  return (
    <div className="plan-detail">
      <header className="plan-heading">
        <div>
          {platform && <h2>{name}</h2>}
          <p>{platform && <strong>{s.plan.name} · {states[s.status]} · </strong>}{period(s)}</p>
        </div>
        <button type="button" className="plan-button" aria-label="Actualizar plan" title="Actualizar plan"
          onClick={state.refresh} disabled={pending}><RefreshCw aria-hidden="true" /></button>
      </header>
      <dl className="plan-usage">
        <div><dt>Familias</dt><dd>{s.usage.families} de {s.plan.families}</dd></div>
        <div><dt>Usuarios</dt><dd>{s.usage.users} de {s.plan.users}</dd></div>
        <div><dt>Dispositivos</dt><dd>{s.usage.devices} de {s.plan.devices}</dd></div>
        <div><dt>Geocercas</dt><dd>{s.usage.geofences} de {s.plan.geofences}</dd></div>
      </dl>
      <p className="plan-note">El cupo de usuarios incluye al propietario y las invitaciones pendientes.</p>
      {message && <p className="plan-success" role="status">{message}</p>}
      <Comparison subscription={s} canEdit={Boolean(canEdit && !action)} onPick={(plan) => start("change_plan", plan)} />
      {!action && (
        <div className="plan-actions">
          {platform && !isFinal && (s.paused || s.access !== "blocked") && (
            <button className="plan-button" type="button" onClick={() => start(s.paused ? "resume" : "pause")}>
              {s.paused ? <CirclePlay aria-hidden="true" /> : <CirclePause aria-hidden="true" />}
              {s.paused ? titles.resume : titles.pause}
            </button>
          )}
          {canEdit && s.simulationEnabled && (
            <button className="plan-button" type="button" onClick={() => start("simulate")}>
              <FlaskConical aria-hidden="true" /> Simular pago
            </button>
          )}
          {!platform && s.canCancel && <button className="plan-button" type="button" onClick={() => start("cancel")}>Cancelar renovación</button>}
        </div>
      )}
      {action && (
        <form className="plan-confirm" aria-label={titles[action]} onSubmit={submit} aria-busy={pending}>
          <h3>{titles[action]} · {name}</h3>
          <p>{impact[action]}</p>
          {action === "simulate" && (
            <div className="plan-payment">
              <label>Resultado
                <select name="outcome" disabled={pending}>
                  <option value="approved">Aprobado</option>
                  <option value="failed">Fallido</option>
                </select>
              </label>
              <label>Importe en centavos
                <input type="number" name="amountMinor" min="1" max="999999999" required defaultValue={100} disabled={pending} />
              </label>
              <label>Moneda
                <select name="currency" disabled={pending}><option>BOB</option><option>USD</option><option>EUR</option></select>
              </label>
            </div>
          )}
          <label>Tu contraseña actual
            <input name="currentPassword" type="password" required autoFocus autoComplete="current-password" disabled={pending} />
          </label>
          {error && <p role="alert">{error}</p>}
          <div className="plan-actions">
            <button type="button" className="plan-button" disabled={pending} onClick={() => setAction(null)}>Volver</button>
            <button type="submit" className="plan-button plan-primary" disabled={pending}>{pending ? "Guardando…" : titles[action]}</button>
          </div>
        </form>
      )}
      {platform && s.simulationEnabled && Boolean(s.recentSimulations?.length) && (
        <SimulationHistory items={s.recentSimulations ?? []} />
      )}
    </div>
  );
}

function simulationAmount({ amountMinor, currency }: SimulationRecord) {
  const format = new Intl.NumberFormat("es-BO", { style: "currency", currency, currencyDisplay: "code" });
  const digits = format.resolvedOptions().maximumFractionDigits ?? 2;
  return format.format(amountMinor / (10 ** digits));
}

function SimulationHistory({ items }: { items: SimulationRecord[] }) {
  return (
    <details className="plan-history">
      <summary>Historial de pagos simulados</summary>
      <p>Hasta 10 pruebas recientes, sin cobros. Hora de La Paz.</p>
      <ol>
        {items.map((item) => (
          <li key={item.eventId}>
            <div>
              <strong>{item.outcome === "approved" ? "Aprobado" : "Fallido"}</strong>
              <time dateTime={item.createdAt}>{dates.format(new Date(item.createdAt))}</time>
            </div>
            <span>{simulationAmount(item)}</span>
          </li>
        ))}
      </ol>
    </details>
  );
}

function Comparison({ subscription: s, canEdit, onPick }: {
  subscription: Subscription;
  canEdit: boolean;
  onPick: (plan: Plan) => void;
}) {
  const rows = [
    ["Familias", (p: Plan) => p.families],
    ["Usuarios", (p: Plan) => p.users],
    ["Dispositivos", (p: Plan) => p.devices],
    ["Historial", (p: Plan) => `${p.historyDays} días`],
    ["Geocercas", (p: Plan) => p.geofences],
    ["Soporte", (p: Plan) => p.support === "priority" ? "Prioritario" : "Estándar"],
  ] as const;

  return (
    <table className="plan-comparison">
      <caption>Capacidades por plan</caption>
      <thead><tr><th scope="col">Límites</th>{s.plans.map((p) => (
        <th scope="col" key={p.code} data-current={s.plan.code === p.code}>{p.name}</th>
      ))}</tr></thead>
      <tbody>
        {rows.map(([label, value]) => (
          <tr key={label}><th scope="row">{label}</th>
            {s.plans.map((p) => <td key={p.code} data-current={s.plan.code === p.code}>{value(p)}</td>)}
          </tr>
        ))}
        {canEdit && (
          <tr><th scope="row">Plan</th>
            {s.plans.map((p) => (
              <td key={p.code} data-current={s.plan.code === p.code}>
                {p.code === s.plan.code ? "Actual" : p.users < s.usage.users || p.families < s.usage.families || p.devices < s.usage.devices || p.geofences < s.usage.geofences ?
                  <span title="El uso actual supera la capacidad de este plan">Sin cupo</span> :
                  <button type="button" className="plan-button" aria-label={`Elegir ${p.name}`} onClick={() => onPick(p)}>Elegir</button>}
              </td>
            ))}
          </tr>
        )}
      </tbody>
    </table>
  );
}
