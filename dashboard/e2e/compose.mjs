// Run the browser journey against freshly built images and an isolated database.
import { randomBytes, randomUUID } from "node:crypto";
import { execFileSync } from "node:child_process";
import { readFileSync } from "node:fs";
import { fileURLToPath } from "node:url";

const root = fileURLToPath(new URL("../../", import.meta.url));
const dashboard = fileURLToPath(new URL("../", import.meta.url));
const project = "apu-e2e-" + randomUUID();
const email = `e2e-${randomUUID()}@example.invalid`;
const password = randomUUID();
const host = "http://127.0.0.1:13107";
const env = Object.fromEntries(Object.entries(process.env).filter(([key]) =>
  !/^(APU_|NEXT_PUBLIC_|COMPOSE_)/i.test(key)
));
Object.assign(env, {
  APU_POSTGRES_DB: "apu_e2e",
  APU_POSTGRES_PORT: "15437",
  APU_POSTGRES_PASSWORD: randomUUID(),
  APU_BACKEND_PORT: "18187",
  APU_DASHBOARD_PORT: "13107",
  APU_ALLOWED_ORIGIN: host,
  APU_PASSWORD_RESET_BASE_URL: host,
  APU_MFA_ENCRYPTION_KEY: randomBytes(32).toString("base64").replace(/=+$/, ""),
  APU_FIELD_ENCRYPTION_KEY: randomBytes(32).toString("base64").replace(/=+$/, ""),
  NEXT_PUBLIC_API_BASE_URL: "http://127.0.0.1:18187/api/v1",
});

function compose(args, extra = {}, input) {
  execFileSync("docker", [
    "compose", "-p", project, "-f", "compose.yaml", "--env-file", ".env.example", ...args,
  ], { cwd: root, input, stdio: input ? ["pipe", "inherit", "inherit"] : "inherit", env: { ...env, ...extra } });
}

try {
  compose(["up", "-d", "--build", "--wait", "--wait-timeout", "120"]);
  compose(["exec", "-T", "-e", "APU_BOOTSTRAP_NAME=E2E", "-e", "APU_BOOTSTRAP_EMAIL",
    "-e", "APU_BOOTSTRAP_PASSWORD", "backend", "apu-admin"], {
    APU_BOOTSTRAP_EMAIL: email, APU_BOOTSTRAP_PASSWORD: password,
  });
  execFileSync(process.execPath, [process.env.npm_execpath, "test:e2e"], {
    cwd: dashboard,
    stdio: "inherit",
    env: {
      ...env,
      APU_E2E_COMPOSE: "true",
      APU_E2E_BROWSER: process.env.APU_E2E_BROWSER ?? "",
      APU_E2E_MAP_PREVIEW: process.env.APU_E2E_MAP_PREVIEW === "1" ? "1" : "",
      APU_E2E_USAGE_PREVIEW: process.env.APU_E2E_USAGE_PREVIEW === "1" ? "1" : "",
      APU_E2E_LIMIT_PREVIEW: process.env.APU_E2E_LIMIT_PREVIEW === "1" ? "1" : "",
      APU_E2E_EMAIL: email,
      APU_E2E_PASSWORD: password,
    },
  });
  compose(["exec", "-T", "backend", "apu-maintenance", "--batch-size=5"]);
  const drill = readFileSync(new URL("../../backend/scripts/verify-restore.sh", import.meta.url), "utf8");
  compose(["exec", "-T", "postgres", "sh", "-s"], {}, drill.replaceAll("\r\n", "\n"));
  // Expire only the disposable records, after the source/restore comparison.
  const db = ["exec", "-T", "postgres", "psql", "-Xq", "-U", "apu", "-d", "apu_e2e", "-v", "ON_ERROR_STOP=1"];
  compose(db, {}, `DO $$ BEGIN
    IF current_database() <> 'apu_e2e' THEN RAISE EXCEPTION 'Unexpected database'; END IF;
    UPDATE location_samples SET captured_at=captured_at-interval '91 days';
    UPDATE location_batches SET expires_at=now()-interval '2 hours';
    UPDATE usage_reports SET day=day-8;
    UPDATE limit_proposals SET expires_at=now()-interval '1 minute';
  END $$;`);
  compose(["--profile", "retention", "up", "-d", "--build", "--no-deps", "retention"]);
  compose(db, {}, `DO $$ BEGIN
    FOR attempt IN 1..30 LOOP
      IF NOT EXISTS (SELECT 1 FROM location_samples) AND NOT EXISTS (SELECT 1 FROM location_batches)
        AND NOT EXISTS (SELECT 1 FROM usage_reports)
        AND NOT EXISTS (SELECT 1 FROM limit_proposals)
        AND EXISTS (SELECT 1 FROM audit_log WHERE action='maintenance.expired_removed'
          AND metadata->>'usage_reports'='1'
          AND metadata->>'limit_proposals'='1'
          AND metadata->>'location_samples'='35' AND metadata->>'location_batches'='2') THEN
        RAISE NOTICE 'Retention verified for synthetic history, usage and receipts';
        RETURN;
      END IF;
      PERFORM pg_sleep(0.5);
    END LOOP;
    RAISE EXCEPTION 'Retention failed';
  END $$;`);
} finally {
  // The project name is generated locally and cannot refer to the normal APU stack.
  compose(["--profile", "retention", "down", "--volumes", "--rmi", "local"]);
}
