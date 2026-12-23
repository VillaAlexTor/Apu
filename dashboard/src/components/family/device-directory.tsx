"use client";

import { QrCode, Smartphone, Unlink } from "lucide-react";
import { QRCodeSVG } from "qrcode.react";
import { useCallback, useEffect, useState } from "react";
import {
  APIError, cancelPairingCode, checkPairingCode, issuePairingCode, listDevices, revokeDevice,
  type Family, type FamilyDevice, type PairingCode,
} from "@/lib/api";
import { ActionDialog } from "@/components/admin/admin-controls";
import { errorMessage } from "./family-controls";
import { DeviceLocations } from "./device-locations";
import { DeviceUsage } from "./device-usage";
import { LimitPlanner } from "./limit-planner";
import "./device-directory.css";

export type PairingCache = () => Map<string, { code: PairingCode; cancelError?: string }>;

type Props = {
  pairing?: PairingCache;
  family: Family;
  organization: string;
  admin?: boolean;
  locked?: boolean;
  onDenied: (cause: unknown) => boolean;
  onUnavailable?: (id: string) => void;
  onChanged?: () => void;
};

const dates = new Intl.DateTimeFormat("es-BO", { dateStyle: "medium", timeZone: "America/La_Paz" });

export function DeviceDirectory({ family, pairing, organization, admin, locked, onDenied, onUnavailable, onChanged }: Props) {
  const [items, setItems] = useState<FamilyDevice[] | null>(null);
  const [code, showCode] = useState<PairingCode | null>(null);
  const [operationError, setOperationError] = useState("");
  const setCode = useCallback((value: PairingCode | null) => {
    if (value) pairing?.().set(family.id, { code: value });
    else pairing?.().delete(family.id);
    showCode(value);
    setOperationError("");
  }, [family.id, pairing]);
  const [target, setTarget] = useState<FamilyDevice | null>(null);
  const [busy, setBusy] = useState(false);
  const [notice, setNotice] = useState("");
  const [failure, setFailure] = useState("");
  const [revision, setRevision] = useState(0);

  const handleError = useCallback((cause: unknown, operation?: "issue" | "cancel") => {
    if (cause instanceof APIError && cause.status === 404 && onUnavailable) {
      onUnavailable(family.id);
    } else if (!onDenied(cause)) {
      if (operation) {
        const text = errorMessage(cause);
        setOperationError(text);
        const remembered = pairing?.().get(family.id);
        if (operation === "cancel" && remembered) remembered.cancelError = text;
      } else setFailure(errorMessage(cause));
    }
  }, [family.id, onDenied, onUnavailable, pairing]);

  const reload = useCallback(() => {
    setFailure("");
    setRevision((n) => n + 1);
  }, []);

  useEffect(() => {
    const controller = new AbortController();
    // Revalidate both the family and the code after returning from another tab.
    const saved = pairing?.().get(family.id);
    listDevices(family, controller.signal).then(async (data) => {
      if (controller.signal.aborted) return;
      if (saved && Date.parse(saved.code.expiresAt) > Date.now()) {
        const { pending } = await checkPairingCode(family, saved.code.id, controller.signal);
        if (controller.signal.aborted) return;
        if (pairing?.().get(family.id) === saved) {
          if (pending) {
            showCode(saved.code);
            setOperationError(saved.cancelError ?? "");
          } else setCode(null);
        }
      } else if (saved) pairing?.().delete(family.id);
      setItems(data);
    }).catch((cause) => {
      if (!controller.signal.aborted) handleError(cause);
    });
    return () => controller.abort();
  }, [family, revision, handleError, pairing, setCode]);

  useEffect(() => {
    if (!code) return;
    const controller = new AbortController();
    let timer: number;
    async function poll(id: string) {
      try {
        const { pending } = await checkPairingCode(family, id, controller.signal);
        if (controller.signal.aborted) return;
        if (!pending) {
          setCode(null);
          setNotice("El código dejó de estar disponible. Se actualizó la lista de dispositivos.");
          reload();
          onChanged?.();
          return;
        }
        setFailure("");
      } catch (cause) {
        if (controller.signal.aborted) return;
        handleError(cause);
        if (cause instanceof APIError && [401, 403, 404].includes(cause.status)) {
          setCode(null);
          return;
        }
      }
      timer = window.setTimeout(() => poll(id), 5000);
    }
    timer = window.setTimeout(() => poll(code.id), 5000);
    return () => { controller.abort(); window.clearTimeout(timer); };
  }, [code, family, reload, handleError, onChanged, setCode]);

  async function toggleCode() {
    if (busy) return;
    setBusy(true);
    setFailure("");
    setNotice("");
    try {
      if (code) {
        await cancelPairingCode(family, code.id);
        setCode(null);
        setNotice("Código invalidado.");
        reload();
      } else {
        setCode(await issuePairingCode(family));
      }
    } catch (cause) {
      handleError(cause, code ? "cancel" : "issue");
    } finally {
      setBusy(false);
    }
  }

  async function unlink(data: FormData) {
    if (!target) return;
    await revokeDevice(family, target.id, String(data.get("currentPassword")));
    setItems((current) => current?.filter((item) => item.id !== target.id) ?? null);
    setNotice("Dispositivo desvinculado.");
    reload();
    onChanged?.();
  }

  return (
    <section className="device-list" aria-label="Dispositivos vinculados">
      <div className="device-title">
        <h3><Smartphone aria-hidden="true" />Dispositivos</h3>
        {(!locked || code) && (
          <button type="button" className="admin-button" disabled={busy || (!code && !items)} onClick={toggleCode}>
            <QrCode aria-hidden="true" />{busy ? "Procesando…" : code ? "Invalidar código" : "Generar código"}
          </button>
        )}
      </div>
      {failure && <p role="alert">{failure} <button className="device-retry" type="button" onClick={reload}>Reintentar</button></p>}
      {operationError && (
        <p role="alert">{operationError} <button type="button" className="device-retry" disabled={busy} onClick={toggleCode}>
          {code ? "Reintentar invalidación" : "Reintentar generación"}
        </button></p>
      )}
      {notice && <p role="status">{notice}</p>}
      {code && <PairingCard code={code} onExpiry={() => { setCode(null); setNotice("El código venció. Genera otro para continuar."); reload(); }} />}
      {!items ? !failure && <p role="status">Consultando dispositivos…</p> : items.length === 0 ?
        <p>Aún no hay dispositivos vinculados a esta familia.</p> : (
          <ul>
            {items.map((item) => (
              <li key={item.id}>
                <div>
                  <strong>{item.alias}</strong>
                  <p>Vinculado el <time dateTime={item.pairedAt}>{dates.format(new Date(item.pairedAt))}</time> · {
                    item.location?.state === "active" ? "Ubicación autorizada" :
                    item.location?.state === "pending" ? "Ubicación pendiente" :
                    item.location?.state === "paused" ? "Ubicación en pausa" : "Sin módulos activos"
                  }</p>
                </div>
                {admin && (
                  <button type="button" className="admin-button" onClick={() => setTarget(item)} aria-label={`Desvincular dispositivo ${item.alias}`}>
                    <Unlink aria-hidden="true" />Desvincular
                  </button>
                )}
              </li>
            ))}
          </ul>
        )}
      {items?.some((item) => item.usage?.available) && !failure && (
        <>
          <DeviceUsage key={family.id} family={family} devices={items} onDenied={onDenied} reload={reload} />
          <LimitPlanner key={`timing-${family.id}`} family={family} devices={items} locked={locked} onDenied={onDenied} />
        </>
      )}
      {items?.some((item) => item.location) && !failure && (
        <DeviceLocations family={family} devices={items} locked={locked} onDenied={onDenied} reload={reload} />
      )}
      {target && (
        <ActionDialog title="Desvincular dispositivo" organization={organization} danger action="Desvincular"
          onClose={() => setTarget(null)} onSubmit={unlink}
          onDenied={(cause) => cause instanceof APIError && cause.code === "current_password_invalid" ? false : onDenied(cause)}>
          <p><strong>{target.alias}</strong> perderá su vínculo con <strong>{family.name}</strong>. Para volver a conectarlo se necesitará un código nuevo.</p>
          {target.usage && <p>Sus informes de tiempo de uso también se borrarán.</p>}
          <label className="admin-field">Tu contraseña actual
            <input name="currentPassword" type="password" autoComplete="current-password" required />
          </label>
        </ActionDialog>
      )}
    </section>
  );
}

function PairingCard({ code, onExpiry }: { code: PairingCode; onExpiry: () => void }) {
  const expires = Date.parse(code.expiresAt);
  const [seconds, setSeconds] = useState(() => Math.ceil((expires - Date.now()) / 1000));
  useEffect(() => {
    const timer = window.setInterval(() => {
      const remaining = Math.ceil((expires - Date.now()) / 1000);
      if (remaining <= 0) onExpiry();
      else setSeconds(remaining);
    }, 1000);
    return () => window.clearInterval(timer);
  }, [expires, onExpiry]);
  if (seconds <= 0) return null;
  return (
    <div className="pairing-box">
      <QRCodeSVG value={code.code} level="M" marginSize={4} size={156} title="Código QR para vincular este dispositivo" />
      <div>
        <p>Escanea el QR o escribe este código en el dispositivo que quieras vincular.</p>
        <strong className="pairing-value">{code.code}</strong>
        <p>Un solo uso · Vence en <time>{Math.floor(seconds / 60)}:{String(seconds % 60).padStart(2, "0")}</time></p>
        <p>Confirma la familia en el dispositivo. El vínculo no activa la ubicación.</p>
      </div>
    </div>
  );
}
