"use client";

import { useState, type FormEvent } from "react";
import Link from "next/link";
import { APIError, renewSession } from "@/lib/api";

const clock = new Intl.DateTimeFormat("es-BO", {
  dateStyle: "medium", timeStyle: "medium", timeZone: "America/La_Paz",
});

export function SessionRenewal({ expiresAt, returnTo }: { expiresAt: string; returnTo: string }) {
  const [expiry, setExpiry] = useState(expiresAt);
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const [renewed, setRenewed] = useState(false);
  const [expired, setExpired] = useState(false);

  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (busy) return;
    const form = event.currentTarget;
    const password = String(new FormData(form).get("currentPassword") ?? "");
    setBusy(true);
    setError("");
    try {
      const result = await renewSession(password);
      setExpiry(result.expiresAt);
      setRenewed(true);
    } catch (cause) {
      setError(cause instanceof APIError ? cause.message : "No se pudo confirmar la renovación. Comprueba la conexión.");
      setExpired(cause instanceof APIError && cause.status === 401 && cause.code !== "current_password_invalid");
    } finally {
      form.reset();
      setBusy(false);
    }
  }

  return (
    <details className="session-renewal">
      <summary>Sesión actual
        <span>Vence el <time dateTime={expiry}>{clock.format(new Date(expiry))}</time> (Bolivia)</span>
      </summary>
      {renewed ? (
        <div role="status">
          Sesión renovada en este navegador.
          <Link className="text-action" href={returnTo}>Volver al panel</Link>
        </div>
      ) : (
        <form className="security-form" aria-label="Renovar sesión" onSubmit={submit}>
          <p>Confirma tu contraseña para ampliar esta sesión. Tus otras sesiones conservarán su vencimiento.</p>
          {!expired && <label>Contraseña actual
            <input name="currentPassword" type="password" autoComplete="current-password"
              disabled={busy} required maxLength={1024} />
          </label>}
          {error && <div className="activation-error" role="alert">{error}</div>}
          {expired
            ? <Link className="text-action" href="/">Iniciar sesión</Link>
            : <button type="submit" disabled={busy}>{busy ? "Renovando…" : "Renovar sesión"}</button>}
        </form>
      )}
    </details>
  );
}
