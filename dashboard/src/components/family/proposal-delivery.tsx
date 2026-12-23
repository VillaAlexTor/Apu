"use client";

import { useEffect, useState } from "react";
import { APIError, getLimitProposal, sendLimitProposal, withdrawLimitProposal,
  type Family, type FamilyDevice, type LimitProposal } from "@/lib/api";
import { errorMessage } from "./family-controls";

export type ProposalProps = {
  family: Family;
  devices: FamilyDevice[];
  locked?: boolean;
  onDenied: (error: unknown) => boolean;
};

const expires = new Intl.DateTimeFormat("es-BO", {
  timeZone: "America/La_Paz", day: "numeric", month: "short", hour: "2-digit", minute: "2-digit", hourCycle: "h23",
});

export function ProposalDelivery({ devices, ...props }: ProposalProps & { code: string | null }) {
  const [selection, choose] = useState("");
  const candidates = devices.filter(d => d.usage?.available);
  const device = candidates.find(d => d.id === selection);
  return (
    <div className="limit-delivery">
      <label className="admin-field">Enviar una propuesta al teléfono
        <select value={device?.id ?? ""} onChange={event => choose(event.target.value)}>
          <option value="">Solo usar el código</option>
          {candidates.map((item, index) => (
            <option key={item.id} value={item.id}>
              {item.alias}{candidates.some(other => other.id !== item.id && other.alias === item.alias) &&
                ` · ${expires.format(Date.parse(item.pairedAt))} (${index + 1})`}
            </option>
          ))}
        </select>
      </label>
      <p>El código incluye solo días, minutos y horas. Enviarlo deja una propuesta disponible durante 24 horas. La persona que usa el teléfono decide si la guarda.</p>
      {device && <Delivery key={device.id} device={device} {...props} />}
    </div>
  );
}

function Delivery({ family, device, code, locked, onDenied }: Omit<ProposalProps, "devices"> & {
  device: FamilyDevice;
  code: string | null;
}) {
  const [current, setCurrent] = useState<LimitProposal | null>(null);
  const [pending, setPending] = useState(false);
  const [status, setStatus] = useState("");
  const [failure, setFailure] = useState("");
  const [attempt, setAttempt] = useState(0);
  useEffect(() => {
    const controller = new AbortController();
    getLimitProposal(family, device.id, controller.signal).then(result => {
      if (controller.signal.aborted) return;
      setCurrent(result);
      setFailure("");
    }).catch(error => {
      if (!controller.signal.aborted && !onDenied(error)) {
        setCurrent(null);
        setFailure(errorMessage(error));
      }
    });
    return () => controller.abort();
  }, [family, device.id, onDenied, attempt]);
  useEffect(() => {
    if (!current?.expiresAt) return;
    const timer = window.setTimeout(() => {
      setStatus("La hora de vencimiento ha pasado. Actualiza la propuesta.");
      setCurrent(null);
      setFailure("Vuelve a comprobar la disponibilidad.");
    }, Math.max(0, Date.parse(current.expiresAt) - Date.now()));
    return () => window.clearTimeout(timer);
  }, [current]);

  async function submit(withdraw: boolean) {
    if (pending || !current || (!withdraw && (!code || locked))) return;
    setPending(true);
    setStatus("");
    setFailure("");
    try {
      const result = withdraw ? await withdrawLimitProposal(family, device.id, current.revision) :
        await sendLimitProposal(family, device.id, current.revision, code!);
      setCurrent(result);
      setStatus(withdraw ? "Propuesta retirada. Las reglas ya guardadas siguen en el teléfono." :
        `Propuesta enviada a ${device.alias}. Falta revisarla en el teléfono.`);
    } catch (error) {
      setCurrent(null);
      if (!onDenied(error)) setFailure(error instanceof APIError ? errorMessage(error) :
        "No se pudo confirmar el cambio. Actualiza la propuesta antes de repetirlo.");
    } finally { setPending(false); }
  }
  return (
    <>
      {failure ? <p role="alert">{failure}</p> : !current ? <p role="status">Consultando propuesta…</p> :
        current.code && current.expiresAt ? (
          <p>Propuesta disponible <strong>{current.code}</strong> · Vence el <time dateTime={current.expiresAt}>
            {expires.format(Date.parse(current.expiresAt))}</time> en Bolivia.</p>
        ) : <p>Sin propuesta pendiente.</p>}
      {status && <p role="status">{status}</p>}
      <div className="limit-actions">
        <button type="button" className="admin-button" disabled={pending || locked || !code || !current || current.code === code}
          onClick={() => void submit(false)}>{current?.code ? "Reemplazar propuesta" : "Enviar propuesta"}</button>
        {current?.code && <button type="button" className="admin-button" disabled={pending}
          onClick={() => void submit(true)}>Retirar propuesta</button>}
        <button type="button" className="admin-button" disabled={pending || (!current && !failure)}
          onClick={() => { setCurrent(null); setStatus(""); setFailure(""); setAttempt(n => n + 1); }}>Actualizar propuesta</button>
      </div>
    </>
  );
}
