import { test, expect, type Browser, type Page } from "@playwright/test";
import { randomUUID } from "node:crypto";
import { TOTP } from "otpauth";
import { pairInstallation } from "./installation";
import { api, compose, site } from "./target";
import { parseTime, restIntervals, timingCode } from "../src/lib/limit-rule";

test("los horarios de APU coinciden con Android y respetan medianoche", () => {
  expect(timingCode({ minutes: 30, days: 127, rest: null })).toBe("5B9-BY9-K7B");
  expect(timingCode({ minutes: 1, days: 1, rest: null })).toBe("SC3-HUM-BCC");
  expect(timingCode({ minutes: 1440, days: 127, rest: { start: 1439, end: 0 } })).toBe("5EY-M64-ZAP");
  expect(timingCode({ minutes: null, days: 96, rest: { start: 0, end: 1 } })).toBe("2MS-27Y-SDM");
  for (const minutes of [0, -1, 1.25, 1441, null]) {
    expect(timingCode({ minutes, days: 127, rest: null })).toBeNull();
  }
  for (const value of ["24:00", "10:60", "9:30", "no", ""]) expect(parseTime(value)).toBeNull();
  expect(parseTime("23:59")).toBe(1439);
  const rest = { start: 1320, end: 360 };
  expect(restIntervals(31, 0, rest)).toEqual([[1320, 1440]]);
  expect(restIntervals(31, 1, rest)).toEqual([[0, 360], [1320, 1440]]);
  expect(restIntervals(31, 5, rest)).toEqual([[0, 360]]);
  expect(restIntervals(31, 6, rest)).toEqual([]);
  expect(restIntervals(96, 0, rest)).toEqual([[0, 360]]);
});

async function planLimits(page: Page, phone?: Awaited<ReturnType<typeof pairInstallation>>) {
  const planner = page.getByRole("region", { name: "Límites y horarios" });
  const toggle = planner.getByRole("button", { name: "Límites y horarios" });
  await toggle.click();
  const code = planner.getByLabel("Código de horario", { exact: true });
  const field = planner.getByLabel("Minutos al día", { exact: true });
  await expect(code).toHaveText("5CA-88F-AP7");
  await field.fill("0");
  await expect(planner.getByRole("alert")).toContainText("1440");
  await expect(code).toHaveCount(0);
  await field.fill("45");
  await planner.getByLabel("Hasta", { exact: true }).fill("22:00");
  await expect(planner.getByRole("alert")).toContainText("distinta");
  await planner.getByLabel("Hasta", { exact: true }).fill("06:00");
  await planner.getByRole("button", { name: "Entre semana" }).click();
  await expect(code).toHaveText("UYR-JK8-Y8U");
  await expect(planner.getByRole("button", { name: "Sábado" })).toHaveAttribute("aria-pressed", "false");
  if (phone) {
    await planner.getByRole("combobox", { name: "Enviar una propuesta al teléfono" }).selectOption({ label: "Teléfono de prueba" });
    await expect(planner.getByText("Sin propuesta pendiente.")).toBeVisible();
    await planner.getByRole("button", { name: "Enviar propuesta" }).click();
    await expect(planner.getByText(/Propuesta enviada a/)).toBeVisible();
    expect(await phone.readProposal()).toBe("UYR-JK8-Y8U");
    await expect(planner.getByRole("button", { name: "Reemplazar propuesta" })).toBeDisabled();
    const size = page.viewportSize();
    for (const width of [360, 1280]) {
      await page.setViewportSize({ width, height: 960 });
      await expect.poll(() => planner.evaluate(el => el.scrollWidth <= el.clientWidth)).toBe(true);
      if (compose && process.env.APU_E2E_LIMIT_PREVIEW === "1") {
        await page.mouse.move(1, 1);
        await planner.screenshot({ path: `../backend/tmp/apu-limites-${width}.png`, animations: "disabled" });
      }
    }
    if (size) await page.setViewportSize(size);
  }
  await planner.getByRole("checkbox", { name: "Límite diario por aplicación" }).uncheck();
  await planner.getByRole("checkbox", { name: "Horario de descanso" }).uncheck();
  await expect(code).toHaveCount(0);
  await planner.getByRole("checkbox", { name: "Horario de descanso" }).check();
  await planner.getByRole("button", { name: "Todos", exact: true }).click();
  await expect(code).toHaveText("5B7-JEA-GTA");
  if (phone) {
    await planner.getByRole("button", { name: "Reemplazar propuesta" }).click();
    await expect(planner.getByRole("button", { name: "Reemplazar propuesta" })).toBeDisabled();
    await expect.poll(() => phone.readProposal()).toBe("5B7-JEA-GTA");
    await planner.getByRole("button", { name: "Retirar propuesta" }).click();
    await expect(planner.getByText("Sin propuesta pendiente.")).toBeVisible();
    expect(await phone.readProposal()).toBeUndefined();
    await planner.getByRole("button", { name: "Enviar propuesta" }).click();
    await expect(planner.getByText(/Propuesta enviada a/)).toBeVisible();
  }
  await toggle.click();
  await expect(code).toHaveCount(0);
}

const operator = process.env.APU_E2E_EMAIL ?? "";
const password = process.env.APU_E2E_PASSWORD ?? "";

async function login(page: Page, email: string, destination: "/platform" | "/admin" | "/familia") {
  await page.goto("/");
  await page.locator("input[name=email]").fill(email);
  await page.locator("input[name=password]").fill(password);
  const loginResult = page.waitForResponse((response) =>
    response.request().method() === "POST" && response.url() === `${api}/auth/login`,
  );
  await page.locator("form button[type=submit]").click();
  expect((await loginResult).status()).toBe(destination === "/familia" ? 200 : 202);
  if (destination !== "/familia") {
    const secret = await page.locator(".mfa-setup code").innerText();
    const totp = new TOTP({ secret });
    await page.getByLabel("Código de verificación").fill(totp.generate());
    await page.getByRole("button", { name: "Activar segundo factor" }).click();
    await page.getByRole("button", { name: "Continuar al panel" }).click();
  }
  // Development mode may need to compile the destination on its first visit.
  await expect(page).toHaveURL(new RegExp(destination + "$"), { timeout: 45_000 });
}

async function confirm(page: Page, pass = password) {
  const form = page.locator(".plan-confirm");
  await form.getByLabel("Tu contraseña actual").fill(pass);
  await form.locator("button[type=submit]").click();
  if (pass === password) await expect(form).toHaveCount(0);
}

async function createLink(page: Page, tenant: string, email: string, role: "tenant_owner" | "guardian", name?: string) {
  const isOwner = role === "tenant_owner";
  const form = page.locator(".platform-action-panel form");
  if (!await form.locator("input[name=email]").isVisible()) {
    await page.getByRole("button", { name: "Invitar usuario" }).click();
  }
  await form.locator("select[name=tenantId]").selectOption({ label: tenant });
  await form.locator("input[name=displayName]").fill(name ?? (isOwner ? "Propietaria de prueba" : "Tutor de prueba"));
  await form.locator("input[name=email]").fill(email);
  await form.locator("select[name=role]").selectOption(role);
  await form.getByRole("button", { name: "Crear invitación" }).click();
  const confirmInvite = page.getByRole("dialog");
  await expect(confirmInvite).toContainText(email);
  await confirmInvite.getByLabel("Tu contraseña actual").fill(password);
  await confirmInvite.getByRole("button", { name: "Crear invitación" }).click();
  await expect(confirmInvite).toHaveCount(0);
  const link = new URL(await page.locator(".activation-ticket code").innerText());
  expect(link.origin).toBe(site);
  expect(link.search).toBe("");
  expect(link.hash.startsWith("#token=")).toBe(true);
  return link;
}

async function invite(page: Page, browser: Browser, tenant: string, role: "tenant_owner" | "guardian",
  email = `${role}-${randomUUID()}@example.invalid`) {
  const isOwner = role === "tenant_owner";
  const link = await createLink(page, tenant, email, role);
  const user = await browser.newPage({ viewport: { width: 390, height: 844 } });
  await user.goto(link.href);
  await user.locator("input[name=password]").fill(password);
  expect(user.url() === site + "/activar").toBe(true);
  await user.locator("input[name=confirmation]").fill(password);
  await user.getByRole("button", { name: "Activar acceso" }).click();
  await expect(user.getByRole("heading", { name: "Acceso activado" })).toBeVisible();
  await login(user, email, isOwner ? "/admin" : "/familia");
  return user;
}

test("operador, propietario y tutor comparten el acceso del plan sin cobros", async ({ page, browser, request }) => {
  if (!/^e2e-[a-z0-9-]+@example\.invalid$/.test(operator) || password.length < 15) {
    throw new Error("Crea un operador temporal en una base de pruebas. Consulta dashboard/README.md.");
  }
  const id = randomUUID();
  const tenant = `Pruebas ${id.slice(0, 8)}`;
  await login(page, operator, "/platform");

  await page.getByRole("button", { name: "Nueva organización" }).click();
  const form = page.locator(".platform-action-panel form");
  await form.locator('input[name=name]').fill(tenant);
  await form.locator('input[name=slug]').fill(`test-${id}`);
  await form.getByRole("button", { name: "Crear organización" }).click();
  await expect(page.getByRole("status")).toContainText("Organización creada");
  const recipient = `owner-${id}@example.invalid`;
  const obsolete = await createLink(page, tenant, recipient, "tenant_owner", "Nombre inicial");
  await page.getByRole("button", { name: "Usuarios", exact: true }).click();
  const search = page.getByPlaceholder("Buscar usuario, correo u organización");
  await search.fill(tenant);
  const pending = page.locator(".user-table tbody tr").filter({ hasText: recipient });
  await expect(pending).toContainText("Vence el");
  await expect(pending).toContainText("Nombre inicial");
  await expect(page.locator(".activation-ticket")).toHaveCount(0);
  const viewport = page.viewportSize()!;
  await page.setViewportSize({ width: 320, height: 740 });
  await expect(pending.locator("time")).toBeVisible();
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true);
  await pending.getByRole("button", { name: "Revocar invitación" }).click();
  const withdrawal = page.getByRole("dialog");
  await expect(withdrawal).toContainText(recipient);
  await withdrawal.getByLabel("Tu contraseña actual").fill(password);
  await withdrawal.getByRole("button", { name: "Revocar invitación" }).click();
  await expect(withdrawal).toHaveCount(0);
  await expect(page.getByRole("status")).toContainText("Invitación revocada");
  await search.fill(recipient);
  await expect(pending).toContainText("Sin invitación vigente");
  await page.setViewportSize(viewport);
  const denied = await request.post(`${api}/auth/activate`, {
    data: { token: new URLSearchParams(obsolete.hash.slice(1)).get("token"), password },
  });
  expect(denied.status()).toBe(400);
  await search.clear();
  const owner = await invite(page, browser, tenant, "tenant_owner", recipient);
  await expect(pending).toContainText("Propietaria de prueba");
  await expect(owner.locator("summary")).toContainText("Plan Familiar");

  await page.getByRole("button", { name: "Planes", exact: true }).click();
  await page.getByRole("searchbox", { name: "Buscar organización" }).fill(tenant);
  await expect(page.locator(".plan-heading h2")).toHaveText(tenant);
  await page.getByRole("button", { name: "Elegir Básico" }).click();
  await confirm(page, "incorrecta");
  await expect(page.locator(".plan-confirm").getByRole("alert")).toContainText("contraseña actual");
  await confirm(page);
  await expect(page.locator(".plan-heading")).toContainText("Básico");
  await expect(page.locator(".audit-rail")).toContainText("Plan actualizado");

  await owner.reload();
  await expect(owner.locator("summary")).toContainText("Plan Básico");
  const create = owner.getByRole("button", { name: "Nueva familia" });
  await create.click();
  await owner.getByLabel("Nombre de la familia").fill("Familia de prueba");
  await owner.getByRole("button", { name: "Crear familia" }).click();
  await expect(owner.locator("summary")).toContainText("1 de 1 familia");
  await expect(create).toBeDisabled();

  await owner.getByRole("button", { name: "Generar código" }).click();
  await expect(owner.locator(".pairing-box svg")).toBeVisible();
  const code = await owner.locator(".pairing-value").innerText();
  const { status, reportUsage } = await pairInstallation(request, code, "Familia de prueba");
  expect(await status()).toBe(200);
  await expect(owner.locator(".pairing-value")).toHaveCount(0);
  await reportUsage(true);
  await planLimits(owner);
  await owner.getByRole("button", { name: "Tiempo de uso", exact: true }).click();
  await expect(owner.locator(".device-usage").getByText("Lectura", { exact: true })).toBeVisible();
  await owner.getByRole("button", { name: "Desvincular dispositivo Teléfono de prueba" }).click();
  const revoke = owner.getByRole("dialog");
  await revoke.getByLabel("Tu contraseña actual").fill(password);
  await revoke.getByRole("button", { name: "Desvincular", exact: true }).click();
  await expect(revoke).toHaveCount(0);
  expect(await status()).toBe(401);

  await page.reload();
  await page.getByRole("button", { name: "Planes", exact: true }).click();
  await page.getByRole("searchbox", { name: "Buscar organización" }).fill(tenant);
  await expect(page.locator(".plan-heading h2")).toHaveText(tenant);
  await expect(page.locator(".plan-usage")).toContainText("1 de 1");
  await page.getByRole("button", { name: "Elegir Familiar" }).click();
  await confirm(page);
  await expect(page.locator(".plan-heading")).toContainText("Familiar");
  await page.getByRole("button", { name: "Panorama", exact: true }).click();
  const tutor = await invite(page, browser, tenant, "guardian");
  await expect(tutor.getByRole("heading", { name: "Aún no tienes familias asignadas" })).toBeVisible();
  await tutor.getByRole("link", { name: "Seguridad" }).click();
  const session = tutor.locator(".session-renewal");
  await session.locator("summary").click();
  const initialExpiry = await session.locator("time").getAttribute("datetime");
  await session.getByLabel("Contraseña actual").fill(password);
  await session.getByRole("button", { name: "Renovar sesión" }).click();
  await expect(session.getByRole("status")).toContainText("Sesión renovada");
  await expect(session.locator("time")).not.toHaveAttribute("datetime", initialExpiry!);
  expect(await tutor.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true);
  await session.getByRole("link", { name: "Volver al panel" }).click();
  await expect(tutor.getByRole("heading", { name: "Aún no tienes familias asignadas" })).toBeVisible();
  await owner.reload();
  await owner.getByRole("button", { name: "Asignar a Tutor de prueba" }).click();
  await owner.getByRole("dialog").getByRole("button", { name: "Asignar", exact: true }).click();
  await expect(owner.getByRole("button", { name: "Desvincular a Tutor de prueba" })).toBeVisible();
  await tutor.getByRole("button", { name: "Actualizar", exact: true }).click();
  const selected = tutor.getByRole("heading", { name: "Familia de prueba" });
  await expect(selected).toBeVisible();
  await tutor.getByRole("button", { name: "Generar código" }).click();
  await expect(tutor.locator(".pairing-value")).toBeVisible();
  const phone = await pairInstallation(request, await tutor.locator(".pairing-value").innerText(), "Familia de prueba");
  const usage = tutor.getByRole("region", { name: "Informes de tiempo de uso" });
  const usageEvents: string[] = [];
  tutor.on("websocket", (socket) => {
    if (socket.url().endsWith("/usage/events")) {
      socket.on("framereceived", (frame) => usageEvents.push(String(frame.payload)));
    }
  });
  const toggle = usage.getByRole("button", { name: "Tiempo de uso", exact: true });
  await planLimits(tutor, phone);
  await toggle.click();
  await expect(usage.getByText(/Sin informes compartidos/)).toBeVisible();
  await usage.getByRole("button", { name: "Actualizar informes" }).click();
  await expect(usage.getByText(/Sin informes compartidos/)).toBeVisible();
  await phone.reportUsage(true);
  await phone.reportUsage(false);
  await expect(usage.getByText("Se compartió solo el total del día.")).toBeVisible();
  await expect(usage.getByText("0 min", { exact: true })).toBeVisible();
  await expect(usage.getByText("2 h 12 min en 2 de 7 días", { exact: true })).toBeVisible();
  await expect(usage.getByText("Sin informe", { exact: true })).toHaveCount(5);
  await expect(usage.getByText("Batería", { exact: true })).toHaveCount(0);
  await phone.reportUsage(false, true);
  await expect(usage.getByText("84 % · Sin cargar")).toBeVisible();
  await expect(usage.getByText("Internet verificado")).toBeVisible();
  await expect(usage.getByText("2 h 12 min en 2 de 7 días")).toBeVisible();
  await usage.getByRole("button", { name: /Ayer/ }).click();
  await expect(usage.getByText("Batería", { exact: true })).toHaveCount(0);
  await expect(usage.getByText("2 h 12 min", { exact: true })).toBeVisible();
  await expect(usage.getByText("Lectura", { exact: true })).toBeVisible();
  await expect(usage.getByText("Registro parcial.")).toBeVisible();
  for (const width of [360, 1280]) {
    await tutor.setViewportSize({ width, height: 880 });
    await expect.poll(() => usage.evaluate((el) => el.scrollWidth <= el.clientWidth)).toBe(true);
    if (compose && process.env.APU_E2E_USAGE_PREVIEW === "1") {
      await tutor.mouse.move(1, 1);
      await usage.screenshot({ path: `../backend/tmp/apu-uso-${width}.png`, animations: "disabled" });
    }
  }
  // A disconnected viewer must discard the displayed report, even before
  // receiving a WebSocket event. A fresh read should reflect offline erasure.
  await tutor.context().setOffline(true);
  try {
    await expect(toggle).toHaveAttribute("aria-expanded", "false");
    await expect(usage.getByText("Lectura", { exact: true })).toHaveCount(0);
    await phone.eraseUsage();
  } finally {
    await tutor.context().setOffline(false);
  }
  await expect(toggle).toHaveAttribute("aria-expanded", "false");
  await toggle.click();
  await expect(usage.getByText(/Sin informes compartidos/)).toBeVisible();
  expect(usageEvents.length).toBeGreaterThanOrEqual(3);
  expect(usageEvents.every((frame) => frame === "refresh")).toBe(true);
  await expect(usage.getByText("Lectura", { exact: true })).toHaveCount(0);
  await toggle.click();
  await phone.reportUsage(true);
  const events: string[] = [];
  tutor.on("websocket", (socket) => {
    if (socket.url().endsWith("/locations/events")) {
      socket.on("framereceived", (frame) => events.push(String(frame.payload)));
    }
  });
  await tutor.getByRole("button", { name: "Solicitar ubicación" }).click();
  await expect(tutor.getByText(/Esperando que se acepte/)).toBeVisible();
  await phone.shareSynthetic();
  const map = tutor.locator(".location-map");
  await expect(map.locator(".leaflet-overlay-pane svg path").first()).toBeVisible();
  await expect(map.getByRole("link", { name: /OpenStreetMap/ })).toBeVisible();
  await expect.poll(() => map.locator("canvas").evaluateAll((tiles) => tiles.some((tile) =>
    (tile as HTMLCanvasElement).getContext("2d")?.getImageData(2, 2, 1, 1).data[3] === 255
  ))).toBe(true);
  await expect(map.getByText("Última ubicación")).toBeVisible();
  await expect(map.getByRole("status").filter({ hasText: "Recibida el" })).toBeVisible();
  await tutor.getByLabel("Fecha en Bolivia").fill("2000-01-01");
  await tutor.getByRole("button", { name: "Ver día", exact: true }).click();
  await expect(tutor.getByText("No hay ubicaciones disponibles para el 01/01/2000.")).toBeVisible();
  await expect(map).toHaveCount(0);
  await tutor.getByRole("button", { name: "Ver todo", exact: true }).click();
  await expect(tutor.getByLabel("Fecha en Bolivia")).toHaveValue("");
  await expect(map.getByText("Última ubicación")).toBeVisible();
  await map.locator("summary").click();
  await expect(map.locator("ol li")).toHaveCount(30);
  await map.getByRole("button", { name: "Ver ubicaciones anteriores" }).click();
  await expect(map.locator("ol li")).toHaveCount(32);
  await map.locator("ol button").last().click();
  await expect(map.getByText("Ubicación anterior")).toBeVisible();
  await map.getByRole("button", { name: "Crear zona aquí" }).click();
  await map.getByLabel("Nombre de la zona").fill("Biblioteca");
  await map.getByRole("button", { name: "Guardar zona" }).click();
  await expect(map.getByRole("button", { name: "Eliminar zona Biblioteca" })).toBeVisible();
  await phone.crossZone();
  await expect(map.getByText("Entrada en Biblioteca")).toBeVisible();
  await expect(map.getByText("Salida de Biblioteca")).toBeVisible();
  await expect(map.locator("ol li")).toHaveCount(35);
  await expect(map.locator("ol button").last()).toHaveAttribute("aria-pressed", "true");
  await map.locator("ol button").first().click();
  await map.locator("summary").click();
  expect(events.length).toBeGreaterThan(0);
  expect(events.every((value) => value === "refresh")).toBe(true);
  await tutor.setViewportSize({ width: 360, height: 780 });
  await expect.poll(() => tutor.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true);
  await expect.poll(() => map.locator(".selected-location").evaluate((element) => {
    const bounds = element.closest(".location-chart")!.getBoundingClientRect();
    const marker = element.getBoundingClientRect();
    return marker.width >= 17 && marker.height >= 17 &&
      Math.abs(marker.left + marker.width / 2 - bounds.left - bounds.width / 2) < 3 &&
      Math.abs(marker.top + marker.height / 2 - bounds.top - bounds.height / 2) < 3;
  })).toBe(true);
  await expect.poll(() => map.locator(".leaflet-overlay-pane svg").first().evaluate((svg) =>
    svg.getBoundingClientRect().width >= svg.closest(".location-chart")!.clientWidth)).toBe(true);
  if (compose && process.env.APU_E2E_MAP_PREVIEW === "1") {
    // Export only the synthetic map, never a page containing account data.
    for (const width of [360, 1280]) {
      await tutor.setViewportSize({ width, height: 880 });
      await tutor.mouse.move(1, 1);
      await expect(map.getByRole("link", { name: /OpenStreetMap/ })).toBeVisible();
      await expect.poll(() => map.locator(".leaflet-tile-loaded").count()).toBeGreaterThan(0);
      await tutor.locator(".device-location").screenshot({
        path: `../backend/tmp/apu-mapa-${width}.png`, animations: "disabled",
      });
    }
    await tutor.setViewportSize({ width: 360, height: 780 });
  }
  await map.getByRole("button", { name: "Eliminar zona Biblioteca" }).click();
  await map.getByRole("button", { name: "Confirmar eliminación" }).click();
  await expect(map.getByText("Entrada en Biblioteca")).toHaveCount(0);
  await tutor.getByRole("button", { name: "Detener ubicación" }).click();
  await tutor.getByRole("button", { name: "Confirmar y detener" }).click();
  await expect(tutor.getByRole("button", { name: "Solicitar ubicación" })).toBeVisible();
  await expect(map).toHaveCount(0);
  expect(await phone.state()).toBe("off");

  await tutor.getByRole("button", { name: "Generar código" }).click();
  const second = await pairInstallation(request, await tutor.locator(".pairing-value").innerText(), "Familia de prueba", "Segundo equipo");
  await expect(tutor.locator(".pairing-value")).toHaveCount(0);
  await expect(tutor.locator(".device-list > ul").getByText("Segundo equipo", { exact: true })).toBeVisible();
  await toggle.click();
  const chooser = usage.getByLabel("Dispositivo del informe");
  await expect(chooser).toHaveValue("");
  await expect(usage.getByText("Lectura", { exact: true })).toHaveCount(0);
  await chooser.selectOption({ label: "Teléfono de prueba" });
  await expect(usage.getByText("Lectura", { exact: true })).toBeVisible();
  await chooser.selectOption({ label: "Segundo equipo" });
  await expect(usage.getByText(/Sin informes compartidos/)).toBeVisible();
  await expect(usage.getByText("Lectura", { exact: true })).toHaveCount(0);
  await second.reportUsage(false, true);
  await expect(usage.getByText("84 % · Sin cargar")).toBeVisible();
  await second.disconnect();
  await expect(usage.getByText("84 % · Sin cargar")).toHaveCount(0);
  await expect(chooser).toHaveValue("");
  await expect(usage.getByText("Lectura", { exact: true })).toHaveCount(0);
  await toggle.click();

  await page.getByRole("button", { name: "Planes", exact: true }).click();
  await page.getByRole("searchbox", { name: "Buscar organización" }).fill(tenant);
  await expect(page.locator(".plan-heading h2")).toHaveText(tenant);
  await page.getByRole("button", { name: "Pausar acceso" }).click();
  await confirm(page);
  await tutor.reload();
  await expect(tutor.getByText(/El acceso está suspendido/)).toBeVisible();
  await expect(selected).toHaveCount(0);
  await page.getByRole("button", { name: "Reanudar acceso" }).click();
  await confirm(page);
  await tutor.reload();
  await expect(selected).toBeVisible();
  await expect(tutor.getByRole("button", { name: "Generar código" })).toBeVisible();

  await page.getByRole("button", { name: "Simular pago" }).click();
  await page.locator("select[name=outcome]").selectOption("failed");
  await confirm(page);
  await expect(page.locator(".plan-heading")).toContainText("Pago pendiente");
  await page.getByRole("button", { name: "Simular pago" }).click();
  await page.locator("select[name=currency]").selectOption("USD");
  await page.locator("input[name=amountMinor]").fill("1234");
  await confirm(page);
  await expect(page.locator(".plan-detail").getByRole("status")).toContainText("No se realizó ningún cobro");
  await expect(page.locator(".plan-heading")).toContainText("Activa");
  await page.setViewportSize({ width: 320, height: 740 });
  const history = page.locator(".plan-history");
  await history.locator("summary").click();
  await expect(history.locator("li")).toHaveCount(2);
  await expect(history.locator("li").first()).toContainText("Aprobado");
  await expect(history.locator("li").first()).toContainText(/12[,.]34/);
  await expect(history.locator("li").first()).toContainText("USD");
  await expect(history.locator("li").last()).toContainText("Fallido");
  await expect(history.locator("li").last()).toContainText("BOB");
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true);
  await page.setViewportSize(viewport);
  await owner.reload();
  await owner.locator("summary").click();
  await expect(owner.locator(".plan-history")).toHaveCount(0);
  await owner.getByRole("button", { name: "Cancelar renovación" }).click();
  await confirm(owner);
  await expect(owner.locator("summary")).toContainText("Cancelada");
  await expect(owner.getByRole("heading", { name: "Familia de prueba" })).toBeVisible();
  await expect(owner.getByRole("button", { name: "Simular pago" })).toHaveCount(0);
  await page.getByRole("button", { name: "Usuarios", exact: true }).click();
  await page.getByPlaceholder("Buscar usuario, correo u organización").fill(tenant);
  const row = page.getByRole("row").filter({ hasText: "Tutor de prueba" });
  await row.locator("select[name=role]").selectOption("tenant_admin");
  await row.getByRole("button", { name: "Guardar rol" }).click();
  const dialog = page.getByRole("dialog");
  await expect(dialog).toContainText("de Tutor a Administrador");
  await dialog.getByLabel("Tu contraseña actual").fill("incorrecta");
  await dialog.getByRole("button", { name: "Cambiar rol" }).click();
  await expect(dialog.getByRole("alert")).toContainText("contraseña actual");
  await dialog.getByLabel("Tu contraseña actual").fill(password);
  await dialog.getByRole("button", { name: "Cambiar rol" }).click();
  await expect(dialog).toHaveCount(0);
  await expect(page.getByRole("status")).toContainText("Rol de Tutor de prueba actualizado");
  await tutor.reload();
  await expect(tutor.locator("input[name=email]")).toBeVisible();
  await tutor.close();
  if (compose) {
    const reset = await browser.newPage({ viewport: { width: 390, height: 844 } });
    // Legacy links are accepted once, but a duplicated parameter must
    // not silently select a different credential. Use synthetic input.
    const dummy = "X".repeat(43);
    await reset.goto(site + "/activar?token=" + dummy);
    await expect(reset.locator("input[name=password]")).toBeVisible();
    expect(reset.url() === site + "/activar").toBe(true);
    await reset.goto(site + "/restablecer?token=" + dummy + "#token=" + dummy);
    await expect(reset.getByRole("heading", { name: "Enlace incompleto" })).toBeVisible();
    expect(reset.url() === site + "/restablecer").toBe(true);
    await reset.goto(site + "/recuperar");
    await reset.locator("input[name=email]").fill(recipient);
    await reset.locator("form button[type=submit]").click();
    const openReset = reset.getByRole("link", { name: "Abrir enlace local de prueba" });
    const href = await openReset.getAttribute("href");
    expect(href?.startsWith("/restablecer#token=")).toBe(true);
    await openReset.click();
    const replacement = randomUUID();
    await reset.locator("input[name=password]").fill(replacement);
    expect(reset.url() === site + "/restablecer").toBe(true);
    await reset.locator("input[name=confirmation]").fill(replacement);
    await reset.getByRole("button", { name: "Restablecer contraseña" }).click();
    await expect(reset.getByRole("heading", { name: "Contraseña actualizada" })).toBeVisible();
    expect((await owner.request.get(api + "/auth/me")).status()).toBe(401);
    await reset.close();
  }
  await owner.close();
});
