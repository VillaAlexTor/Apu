"use client";

import { Building2, X } from "lucide-react";
import { useEffect, useRef, useState, type FormEvent, type ReactNode } from "react";
import { errorMessage } from "@/components/family/family-controls";

export function ActionDialog({ title, organization, action, danger, children, onSubmit, onClose, onDenied }: {
  title: string;
  organization: string;
  action: string;
  danger?: boolean;
  children: ReactNode;
  onSubmit: (data: FormData) => Promise<void>;
  onClose: () => void;
  onDenied: (error: unknown) => boolean;
}) {
  const dialog = useRef<HTMLDialogElement>(null);
  const [pending, setPending] = useState(false);
  const [error, setError] = useState("");

  useEffect(() => {
    const element = dialog.current!;
    element.showModal();
    element.querySelector("input")?.focus();
    return () => element.close();
  }, []);

  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (pending) return;
    setPending(true);
    setError("");
    try {
      await onSubmit(new FormData(event.currentTarget));
      onClose();
    } catch (cause) {
      if (!onDenied(cause)) setError(errorMessage(cause));
      setPending(false);
    }
  }

  return (
    <dialog ref={dialog} className="admin-dialog" aria-labelledby="admin-action-title"
      onCancel={(event) => { event.preventDefault(); if (!pending) onClose(); }}>
      <form onSubmit={submit} aria-busy={pending}>
        <header>
          <h2 id="admin-action-title">{title}</h2>
          <button type="button" aria-label="Cerrar" className="admin-icon" disabled={pending} onClick={onClose}><X aria-hidden="true" /></button>
        </header>
        <p className="admin-dialog-org"><Building2 aria-hidden="true" />{organization}</p>
        {children}
        {error && <p role="alert">{error}</p>}
        <footer>
          <button type="button" className="admin-button" disabled={pending} onClick={onClose}>Cancelar</button>
          <button type="submit" className={danger ? "admin-button danger" : "admin-button primary"} disabled={pending}>
            {pending ? "Guardando…" : action}
          </button>
        </footer>
      </form>
    </dialog>
  );
}
