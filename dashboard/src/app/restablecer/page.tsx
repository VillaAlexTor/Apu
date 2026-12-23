import type { Metadata } from "next";
import Link from "next/link";
import { OneTimeLink } from "@/components/auth/one-time-link";

export const metadata: Metadata = { title: "Restablecer contraseña | APU", referrer: "no-referrer" };

export default function ResetPasswordPage() {
  return (
    <main className="security-page">
      <section className="security-sheet">
        <div className="security-wordmark">APU<span /></div>
        <OneTimeLink purpose="reset">
          <div className="security-complete">
            <h1>Enlace incompleto</h1>
            <p>Vuelve a abrir el enlace original o solicita uno nuevo.</p>
            <Link href="/recuperar">Solicitar otro enlace</Link>
          </div>
        </OneTimeLink>
      </section>
    </main>
  );
}
