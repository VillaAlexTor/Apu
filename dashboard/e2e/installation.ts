import { expect, type APIRequestContext } from "@playwright/test";
import { createHash, generateKeyPairSync, randomUUID, sign } from "node:crypto";

import { api as base } from "./target";

// Disposable installation for the wire contract. Android must create its own key in Keystore.
export async function pairInstallation(request: APIRequestContext, code: string, family: string, alias = "Teléfono de prueba") {
  const preview = await request.post(`${base}/pairing/preview`, { data: { code } });
  expect(preview.status()).toBe(200);
  const { pairingId, familyName, consentVersion } = await preview.json();
  expect(familyName).toBe(family);
  expect(consentVersion).toBe("pairing-v1");

  const { privateKey, publicKey } = generateKeyPairSync("ec", { namedCurve: "prime256v1" });
  const signature = (fields: string[]) => sign("sha256", Buffer.from(fields.join("\n")), privateKey).toString("base64");
  const appVersion = "1.0.0";
  const data = {
    pairingId, code, alias, appVersion, consentVersion, accepted: true,
    publicKey: publicKey.export({ type: "spki", format: "der" }).toString("base64"),
    signature: signature(["apu-pair-v1", pairingId, code.replaceAll("-", ""), alias, appVersion, consentVersion]),
  };
  const confirm = await request.post(`${base}/pairing/confirm`, { data });
  expect(confirm.status()).toBe(201);
  const { id, modules } = await confirm.json();
  expect(id).toBe(pairingId);
  expect(modules).toEqual([]);
  const retry = await request.post(`${base}/pairing/confirm`, { data });
  expect(retry.status()).toBe(400);

  const prove = (action: string) => {
    const timestamp = Math.floor(Date.now() / 1000);
    const nonce = randomUUID();
    return { timestamp, nonce, signature: signature(["apu-device-v1", action, id, String(timestamp), nonce]) };
  };
  const phone = `${base}/devices/${id}`;
  const status = () => request.post(`${phone}/status`, { data: prove("status") });
  return {
    status: async () => (await status()).status(),
    readProposal: async () => {
      const response = await request.post(`${phone}/usage/proposal`, { data: prove("usage-v1\nproposal") });
      expect(response.status()).toBe(200);
      return (await response.json()).code as string | undefined;
    },
    disconnect: async () => {
      const result = await request.post(`${phone}/disconnect`, { data: prove("disconnect") });
      expect(result.status()).toBe(204);
    },
    reportUsage: async (yesterday: boolean, withStatus = false) => {
      const usage = (await (await status()).json()).usage;
      expect(usage.available).toBe(true);
      const at = Date.now() - (yesterday ? 86400000 : 0);
      const day = new Intl.DateTimeFormat("sv-SE", { timeZone: "America/La_Paz" }).format(at);
      const body = JSON.stringify({
        day, minutes: yesterday ? 132 : 0, partial: yesterday,
        snapshot: withStatus ? {
          observedAt: new Date(at).toISOString().slice(0, 16) + ":00Z",
          batteryPercent: 84, charging: false, internet: "validated",
        } : undefined,
        apps: yesterday ? [{ name: "Lectura", minutes: 53 }, { name: "Música", minutes: 24 }, { name: "Dibujo", minutes: 11 }] : [],
      });
      const rid = randomUUID();
      const digest = createHash("sha256").update(body).digest("hex");
      const proof = prove(`usage-v1\nshare\n${usage.revision}\n${rid}\n${digest}`);
      const result = await request.post(`${phone}/usage`, { data: body, headers: {
        "Content-Type": "application/json", "X-APU-Revision": String(usage.revision),
        "Idempotency-Key": rid, "X-APU-Nonce": proof.nonce,
        "X-APU-Timestamp": String(proof.timestamp), "X-APU-Signature": proof.signature,
      } });
      expect(result.status()).toBe(204);
    },
    eraseUsage: async () => {
      const usage = (await (await status()).json()).usage;
      expect(usage.hasReports).toBe(true);
      const result = await request.post(`${phone}/usage/erase`, {
        data: prove(`usage-v1\nerase\n${usage.revision}`), headers: { "X-APU-Revision": String(usage.revision) },
      });
      expect(result.status()).toBe(204);
    },
    shareSynthetic: async () => {
      const pending = (await (await status()).json()).location;
      expect(pending.state).toBe("pending");
      const scope = `location-v1\n${pending.id}\n`;
      const grant = await request.post(`${phone}/location-consents/${pending.id}/grant`, {
        data: { ...prove(scope + "grant-zones"), geofences: true },
      });
      expect(grant.status()).toBe(204);
      const active = (await (await status()).json()).location;
      expect(active.state).toBe("active");
      const start = Date.parse(active.grantedAt) + 1;
      const samples = Array.from({ length: 32 }, (_, i) => ({
        event_id: randomUUID(), captured_at: new Date(start + i).toISOString(),
        latitude: -16.4956 + (i - 31) / 100000, longitude: -68.1339 + (31 - i) / 100000, accuracy_m: 35,
      }));
      const body = JSON.stringify({ samples });
      const batch = randomUUID();
      const digest = createHash("sha256").update(body).digest("hex");
      for (let attempt = 0; attempt < 2; attempt++) {
        const proof = prove(`${scope}upload\n${batch}\n${digest}`);
        const response = await request.post(`${phone}/locations`, { data: body, headers: {
          "Content-Type": "application/json",
          "Idempotency-Key": batch, "X-APU-Consent": pending.id,
          "X-APU-Nonce": proof.nonce, "X-APU-Timestamp": String(proof.timestamp),
          "X-APU-Signature": proof.signature,
        } });
        expect(response.status()).toBe(202);
      }
    },
    crossZone: async () => {
      const access = (await (await status()).json()).location;
      expect(access.geofences).toBe(true);
      const start = Date.now() - 3;
      const samples = [-16.4956, -16.50, -16.4956].map((latitude, i) => ({
        event_id: randomUUID(), captured_at: new Date(start + i).toISOString(),
        latitude, longitude: -68.1339, accuracy_m: 15,
      }));
      const body = JSON.stringify({ samples });
      const batch = randomUUID();
      const digest = createHash("sha256").update(body).digest("hex");
      const proof = prove(`location-v1\n${access.id}\nupload\n${batch}\n${digest}`);
      const response = await request.post(`${phone}/locations`, { data: body, headers: {
        "Content-Type": "application/json",
        "Idempotency-Key": batch, "X-APU-Consent": access.id,
        "X-APU-Nonce": proof.nonce, "X-APU-Timestamp": String(proof.timestamp),
        "X-APU-Signature": proof.signature,
      } });
      expect(response.status()).toBe(202);
    },
    state: async () => (await (await status()).json()).location.state,
  };
}
