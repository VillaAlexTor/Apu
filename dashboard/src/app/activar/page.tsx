import type { Metadata } from "next";
import Link from "next/link";
import { OneTimeLink } from "@/components/auth/one-time-link";

export const metadata: Metadata = { title: "Activar acceso | APU", referrer: "no-referrer" };

export default function ActivatePage() {
  return (
    <main className="activation-page">
      <section className="activation-sheet">
        <div className="activation-brand">APU<span /></div>
        <OneTimeLink purpose="activation">
          <div className="activation-complete">
            <h1>Invitación incompleta</h1>
            <p>Vuelve a abrir el enlace original o solicita una nueva invitación al administrador.</p>
            <Link href="/">Volver al acceso</Link>
          </div>
        </OneTimeLink>
      </section>
    </main>
  );
}
