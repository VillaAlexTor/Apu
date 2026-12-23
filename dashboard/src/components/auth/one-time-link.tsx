"use client";

import { useEffect, useState, type ReactNode } from "react";
import { ActivationForm } from "./activation-form";
import { ResetPasswordForm } from "./reset-password-form";

export function OneTimeLink({ purpose, children }: {
  purpose: "activation" | "reset";
  children: ReactNode;
}) {
  const [token, setToken] = useState<string | null>(null);

  useEffect(() => {
    let subscribed = true;
    function readLink() {
      const url = new URL(window.location.href);
      const fragment = new URLSearchParams(url.hash.slice(1));
      // Read existing query links during the transition. Reject ambiguous
      // credentials and keep the one-time secret out of history and storage.
      const values = [...fragment.getAll("token"), ...url.searchParams.getAll("token")];
      if (values.length) window.history.replaceState(window.history.state, "", url.pathname);
      setToken(values.length === 1 && /^[A-Za-z0-9_-]{43}$/.test(values[0]) ? values[0] : "");
    }
    // Strict Mode can mount and unmount an effect before the first paint.
    queueMicrotask(() => { if (subscribed) readLink(); });
    window.addEventListener("hashchange", readLink);
    return () => {
      subscribed = false;
      window.removeEventListener("hashchange", readLink);
    };
  }, []);

  if (token === null) return <p role="status">Comprobando el enlace…</p>;
  if (!token) return children;
  return purpose === "activation"
    ? <ActivationForm key={token} token={token} />
    : <ResetPasswordForm key={token} token={token} />;
}
