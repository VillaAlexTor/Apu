# 🏔️ APU — Control parental transparente

> *Apu*: en la cosmovisión andina, el espíritu protector de las montañas que cuida a la comunidad.

**APU** es un servicio SaaS privado de control parental para Android. El
operador crea cuentas de clientes que, mediante una suscripción mensual, pueden
administrar usuarios, familias y dispositivos desde un panel web.

---

## 📑 Tabla de contenidos

1. [Principios del proyecto](#-principios-del-proyecto)
2. [Funcionalidades y roadmap](#-funcionalidades-y-roadmap)
3. [Arquitectura](#-arquitectura)
4. [Stack tecnológico](#-stack-tecnológico)
5. [Estructura del repositorio](#-estructura-del-repositorio)
6. [Modelo de datos](#-modelo-de-datos)
7. [API (resumen)](#-api-resumen)
8. [Flujo de emparejamiento](#-flujo-de-emparejamiento)
9. [Monitoreo de mensajes](#-monitoreo-de-mensajes-fase-4)
10. [Seguridad y privacidad](#-seguridad-y-privacidad)
11. [Instalación y desarrollo](#-instalación-y-desarrollo)
12. [Distribución (APK directo)](#-distribución-apk-directo)
13. [Permisos de Android](#-permisos-de-android)
14. [Consideraciones legales y éticas](#-consideraciones-legales-y-éticas)
15. [Contribuir](#-contribuir)
16. [Licencia](#-licencia)

El [índice de documentación](docs/README.md) reúne los contratos técnicos y
las decisiones comerciales. El backend y el panel web se pueden ejecutar
[con Docker](docs/docker.md). La [app Android](android/README.md) permite vincular un teléfono de prueba por código.

---

## 🧭 Principios del proyecto

| Principio | Qué significa en la práctica |
|---|---|
| **Transparencia** | APU se identifica con su icono y nombre. La persona que usa el teléfono puede revisar o finalizar el vínculo desde la app. |
| **Conocimiento del menor** | El primer arranque muestra una pantalla clara con lo que se monitorea. El menor puede ver en su propia app qué datos se van a compartir. |
| **Minimización de datos** | Se recolecta lo necesario para cada función activada. Posibles cambios a futuro |
| **Control del tutor, con límites** | El tutor decide qué módulos activar. |
| **Seguridad primero** | Cifrado en tránsito y en reposo, tokens ligados al dispositivo, retención limitada. |
| **Uso autorizado** | APU es para clientes que tienen autoridad legal sobre los dispositivos. No está diseñada ni se debe usar para vigilar a otros adultos. |

---

## 🚀 Funcionalidades y roadmap

### Fase 1 — MVP: emparejamiento y ubicación
- [x] Activación por invitación e inicio de sesión de tutores
- [x] API de familias y asignación de tutores
- [x] Gestión de familias y tutores en el panel del cliente
- [x] Consulta de familias asignadas en el panel del tutor
- [x] Planes comerciales, control de cupos y pagos simulados
- [x] Código y QR en el panel, API de emparejamiento y revocación
- [x] Cliente Android con código manual, consentimiento y claves en Keystore
- [x] Ubicación iniciada desde Android con notificación visible y botón de parada
- [x] Historial paginado con retención según permiso y plan
- [x] Zonas de aviso con aceptación independiente y eventos de entrada y salida

Consulta la [guía del mapa y la ubicación](docs/api/ubicacion.md) para habilitar
el módulo localmente. Las pruebas del MVP utilizan datos sintéticos.

### Tiempo de uso en pruebas locales

El [ensayo de tiempo de uso](docs/api/tiempo-de-uso.md) requiere Android 9
o posterior y la versión de depuración.

- [x] Vista previa y envío manual del total diario
- [x] Desglose opcional de hasta cinco aplicaciones visibles
- [x] Resumen semanal de los días compartidos en `/familia` y `/admin`
- [x] Lectura opcional de batería y conexión al preparar el informe de hoy
- [x] Meta diaria voluntaria guardada solo en el teléfono
- [x] [Límites por aplicación y descansos por día de la semana](docs/api/limites-horarios.md) con avisos locales
- [x] [Suspensión local por minutos y descansos](docs/android-bloqueo-administrado.md) en Android administrado de laboratorio, con selección explícita y liberación desde la notificación
- [x] [Pausas en teléfonos personales](docs/android-bloqueo-personal.md) con selección local, límites diarios y descansos, incluso sin vincular a una familia
- [x] Propuestas desde `/admin` y `/familia` mediante código o envío temporal para revisión en Android
- [x] [Diagnóstico USB y paquete de laboratorio](docs/pruebas-ubicacion-android.md)
- [ ] Verificar consumo y permisos en hardware y revisar la distribución

### Fase 3 — Límites y filtrado
- [ ] Presupuestos por categoría y revisión de los avisos en equipos físicos
- [ ] Bloqueo remoto de apps (comando vía FCM)
- [ ] Filtro web por DNS mediante `VpnService` local
- [ ] Solicitudes del menor: "pedir más tiempo" → aprobación del tutor

### Fase 4 — Mensajes y chats *(opt-in, transparente)*
- [ ] Lectura de **contenido de notificaciones** de apps de mensajería
- [ ] Alertas por palabras o patrones de riesgo configurables
- [ ] Ver [Monitoreo de mensajes](#-monitoreo-de-mensajes-fase-4)

### Fase 5 — Madurez
- [ ] Cumplimiento de políticas de Google Play (si se publica)
- [ ] Soporte de múltiples hijos y múltiples tutores por familia
- [ ] Auditoría de seguridad externa
- [ ] Internacionalización (es / en / qu / ay)

---

## 🏗️ Arquitectura

```
┌─────────────────────┐        HTTPS / TLS         ┌──────────────────────────┐
│  APU Hija (Android) │ ─────────────────────────► │      API Backend (Go)    │
│  Kotlin             │ ◄───────────────────────── │  REST + WebSocket        │
│  - Ubicación        │      comandos (FCM)        │  - Sesiones y roles      │
│  - Uso de apps      │                            │  - Reglas y eventos      │
│  - Filtro DNS (VPN) │                            │  - Notificaciones        │
│  - Notificaciones   │                            └────────────┬─────────────┘
└─────────────────────┘                                         │
                                                                ▼
┌─────────────────────┐        HTTPS / TLS         ┌──────────────────────────┐
│  Panel de tutores   │ ─────────────────────────► │      PostgreSQL          │
│  Next.js + React    │                            │  (datos sensibles        │
│  shadcn/ui + Zustand│                            │   cifrados a nivel campo)│
└─────────────────────┘                            └──────────────────────────┘
```

**Flujo general:**
1. La app hija recolecta datos y los envía por lotes al backend (WorkManager para ahorrar batería).
2. El backend valida, almacena y evalúa reglas (zonas seguras, límites, alertas).
3. El panel consulta la API y recibe actualizaciones en tiempo real por WebSocket.
4. El tutor envía comandos (bloquear, pedir ubicación) → backend → **FCM** → app hija.

---

## 🧰 Stack tecnológico

| Capa | Tecnología |
|---|---|
| **App hija** | Kotlin, Jetpack Compose, WorkManager, Room (cola local), Retrofit/OkHttp |
| **Backend** | Go, Chi, pgx, sesiones opacas, WebSocket (`coder/websocket`) |
| **Base de datos** | PostgreSQL |
| **Panel web** | Next.js, React, TypeScript, Tailwind CSS, shadcn/ui, Zustand |
| **Push / comandos** | Firebase Cloud Messaging (FCM) |
| **Mapas** | Leaflet + OpenStreetMap (sin dependencia de Google Maps) |
| **Infra / tooling** | Docker, Docker Compose, GitHub Actions; scripts de apoyo en Python |

---

## 📁 Estructura del repositorio

```
apu/
├── README.md
├── LICENSE
├── compose.yaml
├── docs/
│   ├── arquitectura.md
│   ├── arquitectura-saas.md   # Modelo multiusuario y multi-tenant
│   ├── decisiones-adr.md       # Decisiones de arquitectura
│   ├── requisitos.md            # Alcance y criterios del MVP
│   ├── usuarios-roles.md        # Roles del operador y clientes
│   ├── suscripciones-facturacion.md
│   ├── planes-comerciales.md
│   ├── panel-administracion.md
│   ├── tenant-isolation.md
│   ├── glosario-dominio.md      # Vocabulario común
│   ├── modelo-dominio.md        # Entidades y reglas
│   ├── flujos.md                # Flujos funcionales
│   ├── matriz-autorizacion.md   # Permisos por actor
│   ├── modelo-amenazas.md        # Threat model (STRIDE)
│   ├── privacidad.md             # Política de datos
│   ├── politica-privacidad.md    # Política SaaS (borrador legal)
│   ├── terminos-servicio.md      # Términos (borrador legal)
│   ├── sla-soporte.md
│   ├── backup-recuperacion.md
│   ├── guia-desarrollo.md       # Desarrollo local
│   ├── convenciones-codigo.md   # Estándares de implementación
│   ├── base-datos.md            # PostgreSQL y migraciones
│   ├── eventos.md               # Eventos y WebSocket
│   ├── observabilidad.md        # Logs, métricas y alertas
│   ├── despliegue.md            # Entornos y operación
│   ├── release.md               # Publicación y rollback
│   ├── estrategia-pruebas.md     # Estrategia y criterios de pruebas
│   ├── plan-implementacion.md    # Orden de construcción
│   └── api/                      # Contrato OpenAPI
├── backend/                      # Go
│   ├── cmd/apu-server/
│   ├── internal/
│   │   ├── auth/
│   │   ├── device/
│   │   ├── location/
│   │   ├── usage/
│   │   ├── rules/
│   │   ├── messages/
│   │   ├── push/
│   │   └── storage/
│   ├── migrations/
│   └── go.mod
├── dashboard/                    # Next.js
│   ├── src/
│   │   ├── app/
│   │   ├── components/
│   │   ├── lib/
│   │   └── stores/               # Zustand
│   └── package.json
├── android/                      # Kotlin
│   ├── app/
│   │   └── src/main/java/app/apu/familia/
│   └── build.gradle.kts
└── tools/                        # Python: scripts auxiliares
```

---

## 🗄️ Modelo de datos

La identidad, las membresías, las familias, las suscripciones y la auditoría están definidas en
las [migraciones de PostgreSQL](backend/internal/database/migrations/).
Un tutor utiliza una cuenta de `users` con el rol `guardian` en `tenant_users`.
La tabla `family_guardians` vincula esa membresía con una familia de la misma
organización. Ver [modelo de familias](docs/base-datos.md#familias-y-tutores).

El [emparejamiento](docs/api/emparejamiento.md) usa `pairing_codes`, `devices`
y `device_nonces`. La [migración de dispositivos](backend/internal/database/migrations/00006_pairing.sql)
define las claves, el consentimiento y la revocación. El siguiente esquema
ilustra módulos futuros que aún no se han migrado.

```sql
-- Módulos activos (lo que el menor puede ver que está activo)
CREATE TABLE device_modules (
    device_id  UUID REFERENCES devices(id),
    module     TEXT NOT NULL,              -- location | usage | web_filter | messages
    enabled    BOOLEAN NOT NULL DEFAULT false,
    enabled_at TIMESTAMPTZ,
    PRIMARY KEY (device_id, module)
);

CREATE TABLE locations (
    id          BIGSERIAL PRIMARY KEY,
    device_id   UUID REFERENCES devices(id),
    lat         DOUBLE PRECISION NOT NULL,
    lng         DOUBLE PRECISION NOT NULL,
    accuracy_m  REAL,
    recorded_at TIMESTAMPTZ NOT NULL
);

CREATE TABLE usage_reports (
    device_id UUID NOT NULL REFERENCES devices(id),
    day DATE NOT NULL,
    report_id UUID NOT NULL,
    consent_version TEXT NOT NULL,
    shared_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp(),
    ciphertext BYTEA NOT NULL,
    PRIMARY KEY (device_id, day),
    UNIQUE (device_id, report_id)
);

CREATE TABLE rules (
    id         UUID PRIMARY KEY,
    device_id  UUID REFERENCES devices(id),
    type       TEXT NOT NULL,              -- app_limit | schedule | geofence | web_block
    payload    JSONB NOT NULL,
    active     BOOLEAN DEFAULT true
);
```

---

## 🔌 API (resumen)

Base: `https://<host>/api/v1`

| Método | Ruta | Descripción |
|---|---|---|
| `POST` | `/auth/login` | Crea una sesión y resuelve el dashboard por rol |
| `GET` | `/auth/me` | Devuelve la identidad de la sesión actual |
| `POST` | `/auth/logout` | Revoca la sesión actual (requiere CSRF) |
| `POST` | `/auth/activate` | Acepta una invitación de un solo uso |
| `POST` | `/auth/password/reset/request` | Solicita recuperación con respuesta uniforme |
| `POST` | `/auth/password/reset/confirm` | Restablece la contraseña y revoca sesiones |
| `POST` | `/auth/password/change` | Reautentica, cambia la contraseña y revoca sesiones |
| `POST` | `/auth/mfa/enroll` | Prepara el alta TOTP tras validar la contraseña |
| `POST` | `/auth/mfa/enroll/confirm` | Activa TOTP y entrega códigos de recuperación |
| `POST` | `/auth/mfa/verify` | Verifica TOTP o un código de recuperación |
| `GET/POST` | `/platform/tenants` | Lista o crea organizaciones (platform admin) |
| `GET` | `/platform/users` | Lista usuarios, roles y sesiones (platform admin) |
| `POST` | `/platform/invitations` | Invita o asigna usuarios (platform admin) |
| `GET` | `/platform/audit` | Consulta auditoría operacional (platform admin) |
| `GET/PATCH` | `/platform/tenants/{tenantId}/subscription` | Consulta o gestiona el plan |
| `POST` | `/platform/tenants/{tenantId}/subscription/simulate` | Simula un pago en local/test |
| `GET` | `/tenants/{tenantId}/subscription` | Plan y consumo del cliente |
| `POST` | `/tenants/{tenantId}/subscription/cancel` | Cancela al fin del periodo |
| `GET/POST` | `/tenants/{tenantId}/families` | Lista o crea familias |
| `GET/PATCH` | `/tenants/{tenantId}/families/{familyId}` | Consulta o renombra una familia |
| `GET` | `/tenants/{tenantId}/guardians` | Lista tutores disponibles |
| `GET` | `/tenants/{tenantId}/families/{familyId}/guardians` | Lista tutores vinculados |
| `PUT/DELETE` | `/tenants/{tenantId}/families/{familyId}/guardians/{userId}` | Asigna o desvincula un tutor |

Consulta los [permisos y ejemplos de familias](docs/api/README.md#familias-y-tutores).
Las rutas de [emparejamiento y revocación](docs/api/emparejamiento.md) también
están disponibles. El [contrato de ubicación](docs/api/ubicacion.md) incluye
consentimiento, lotes firmados, historial, zonas y actualizaciones por
[WebSocket entre servidores](docs/eventos.md#websocket).
El [laboratorio de HAProxy](docs/balanceador.md) comprueba sesiones, avisos
y recuperación de la API con dos réplicas y datos sintéticos.
El [ensayo de tiempo de uso](docs/api/tiempo-de-uso.md) añade
`POST /devices/{deviceId}/usage` y `POST /devices/{deviceId}/usage/erase`.
Los miembros autorizados consultan
`GET /tenants/{tenantId}/families/{familyId}/devices/{deviceId}/usage`.

Las siguientes rutas están en planificación.

| Método | Ruta | Descripción |
|---|---|---|
| `PUT`  | `/devices/:id/modules` | Activa/desactiva módulos |
| `GET/POST/DELETE` | `/devices/:id/rules` | CRUD de reglas |
| `POST` | `/devices/:id/commands` | Envía comando (bloquear, pedir ubicación) |
| `WS`   | `/ws` | Actualizaciones en tiempo real para el panel |

---

## 🔗 Flujo de emparejamiento

1. En `/familia` o `/admin` selecciona una familia y pulsa **Generar código**.
2. El panel muestra un QR y un código de 16 caracteres válido durante cinco minutos. Puedes invalidarlo antes de que venza.
3. En Android, escribe o pega el código y pulsa **Revisar vínculo**. Comprueba la organización y la familia, elige un alias, marca la aceptación y pulsa **Vincular teléfono**. Puedes cancelar sin registrar el teléfono.
4. El vínculo se crea sin módulos activos. La administración puede revocarlo con su contraseña. La instalación también puede desvincularse.

La prueba de navegador simula la instalación. La [app Android](android/README.md)
usa Keystore y entrada manual. No solicita acceso a la cámara.

---

## 💬 Monitoreo de mensajes (Fase 4)

Esta es la función más sensible del proyecto y se trata con reglas propias.

**Cómo funciona técnicamente:**
- Se usa `NotificationListenerService`, que lee el contenido de las **notificaciones** que muestran las apps de mensajería (WhatsApp, Telegram, Messenger, SMS, etc.).
- Apps como WhatsApp usan cifrado de extremo a extremo; APU **no rompe ese cifrado**, solo accede a lo que el propio sistema muestra en pantalla como notificación.
- Limitaciones: no se ven mensajes que el menor lee con la app abierta sin notificación, ni los borrados antes de llegar a la bandeja.

**Reglas de diseño obligatorias:**
1. **Cifrado extremo a tutor**: el contenido se cifra en el dispositivo con la clave pública del tutor; el servidor solo almacena texto cifrado.
2. **Retención corta**: por defecto 7 días, configurable, con borrado automático.
3. **Registro de auditoría**: cada acceso del tutor a mensajes queda registrado.

---

## 🔐 Seguridad y privacidad

**Comunicación**
- En Android, HTTPS con validación del sistema. Solo la variante de depuración admite HTTP en `127.0.0.1` para el servidor local.
- Sesiones opacas de vida limitada, revocables y almacenadas únicamente como hash; cookies `HttpOnly`, `Secure` en producción y protección CSRF.

**Autenticación**
- Contraseñas con **Argon2id**, mínimo de 15 caracteres y rechazo de claves
  conocidas. MFA TOTP obligatorio para `platform_admin`, `tenant_owner` y
  `tenant_admin`; `guardian` no lo requiere en este corte.
- Recuperación con respuesta uniforme y token de un solo uso; restablecer o
  cambiar la contraseña revoca todas las sesiones.
- Claves de dispositivo en **Android Keystore**; la app firma la confirmación, la consulta de estado y la desvinculación.

**Datos**
- Cifrado en reposo (disco) y **cifrado a nivel de campo** para ubicaciones y mensajes.
- Retención limitada y borrado automático configurable.
- Minimización: solo se recolecta lo que el módulo activo requiere.

**Backend**
- Validación estricta de entrada, *rate limiting* y consultas parametrizadas con `pgx`.
- Aislamiento por familia: toda consulta se filtra por `family_id` (previene IDOR).
- Secretos fuera del repositorio (variables de entorno / gestor de secretos).

**Proceso**
- [x] Modelo de amenazas (STRIDE) en `docs/modelo-amenazas.md`
- [ ] Análisis estático (`gosec`, `staticcheck`, Detekt) en CI
- [ ] Escaneo de dependencias (`govulncheck`, `npm audit`, Dependabot)
- [ ] Pentest antes de cualquier uso fuera de pruebas internas
- [x] Política de divulgación responsable (`SECURITY.md`)

---

## 🛠️ Instalación y desarrollo

### Requisitos
- Go 1.26.12+
- Node.js 24 LTS y pnpm 10
- PostgreSQL 18
- Android Studio (Koala o superior), JDK 17
- Docker y Docker Compose para ejecutar el stack integrado

### 1. Clonar

```bash
git clone https://github.com/VillaAlexTor/apu.git
cd apu
```

### 2. Backend (Go)

```bash
cd backend
APU_ENV=local \
APU_HTTP_ADDR=:8081 \
APU_DATABASE_URL='postgres://apu:apu_local_only@localhost:5433/apu?sslmode=disable' \
go run ./cmd/apu-api
```

En local, el backend ejecuta las migraciones pendientes al iniciar. En staging
y producción, [`apu-migrate` prepara la base](docs/despliegue.md#migraciones)
antes del arranque con una cuenta separada de la API.
El acceso usa sesiones y el primer administrador se crea con el
comando documentado en `docs/docker.md`. El dashboard `/platform` permite
crear organizaciones, invitar usuarios, asignar roles, controlar estados,
revocar sesiones, consultar auditoría y gestionar suscripciones. El simulador
se habilita en Compose local y solo admite operaciones ficticias.

El mapa en `/familia` y `/admin` requiere una clave independiente
`APU_FIELD_ENCRYPTION_KEY`. Sigue la [guía de configuración](docs/api/ubicacion.md)
antes del arranque y revisa la [limpieza periódica opcional](docs/docker.md#limpieza-periódica-opcional).
Desde **Seguridad** puedes renovar la sesión o cambiar la contraseña.

### 3. Panel (Next.js)

```bash
cd dashboard
pnpm install
pnpm dev
```

### 4. App Android

Compila con JDK 17 y Android SDK 36. Consulta la [guía de Android](android/README.md)
para instalar la app, conectar la API local y ejecutar las pruebas.

### 5. Todo con Docker

```bash
docker compose up --build
```

Consulta [la guía completa de Docker](docs/docker.md) para ejecutar únicamente
el frontend, el backend con PostgreSQL o todo el stack, además de los comandos
de diagnóstico y limpieza.

---

## 📦 Distribución (APK directo)

La versión local es un APK de depuración para dispositivos de prueba con
Android 8.0 o posterior. Usa datos sintéticos y el servidor local.

```bash
cd android
bash gradlew :app:assembleDebug
adb reverse tcp:8081 tcp:8081
adb install -r app/build/outputs/apk/debug/app-debug.apk
```

No hay distribución pública ni firma de producción configurada.

---

## 📱 Permisos de Android

El emparejamiento manual solo requiere conectividad. Android solicita los
permisos de ubicación y notificaciones al aceptar compartir. El servicio
visible se detiene desde la app o su notificación. El acceso de uso se declara
en `debug`, `personal` y `managed` y se activa en Ajustes. VPN, accesibilidad y lectura de
notificaciones siguen fuera del producto actual. [APU Personal](docs/android-bloqueo-personal.md)
muestra una pausa voluntaria. La suspensión por el sistema requiere un
[emulador administrado de laboratorio](docs/android-bloqueo-administrado.md).

| Permiso / API | Para qué se usa | Módulo |
|---|---|---|
| `ACCESS_COARSE_LOCATION` / `ACCESS_FINE_LOCATION` | Ubicación aproximada o precisa | Ubicación |
| `FOREGROUND_SERVICE` / `FOREGROUND_SERVICE_LOCATION` | Servicio visible durante el envío | Ubicación |
| `PACKAGE_USAGE_STATS` | Tiempo de uso por app | Uso |
| `SYSTEM_ALERT_WINDOW` | Mostrar la pausa sobre la aplicación elegida solo en `personal` | Límites |
| `FOREGROUND_SERVICE_SPECIAL_USE` | Sesión visible de avisos o bloqueo en laboratorio | Límites |
| `BIND_DEVICE_ADMIN` | Protege el receptor de administración exclusivo de `managed` | Límites |
| `DevicePolicyManager.setPackagesSuspended` | Pausar y liberar las aplicaciones elegidas en el perfil administrado | Límites |
| `POST_NOTIFICATIONS` | Notificación permanente y avisos | Todos |
| `INTERNET`, `ACCESS_NETWORK_STATE` | Sincronización | Todos |

Los permisos que requieren una decisión de la persona se solicitan al activar
el módulo. La administración del emulador se configura por separado.

---

## ⚖️ Consideraciones legales y éticas

- **Uso previsto:** madres, padres o tutores legales de **menores de edad**, con conocimiento del menor.
- **Prohibido:** instalar APU en dispositivos de otros adultos, parejas, exparejas o terceros. Eso constituye vigilancia no consentida y es delito en muchas jurisdicciones.
- **Privacidad del menor:** en Bolivia, el Código Niña, Niño y Adolescente (Ley 548) reconoce derechos de privacidad e intimidad de los menores. 
- **Proporcionalidad:** el monitoreo debe adecuarse a la edad. Un menor de 8 años y uno de 16 no necesitan el mismo nivel de supervisión.
- **Acompañar, no solo vigilar:** APU busca complementar el diálogo familiar, no sustituirlo.
- **Datos personales:** al tratar datos de menores se deben aplicar principios de licitud, finalidad, minimización y seguridad.

Este proyecto se ofrece sin garantías; quien lo use es responsable del cumplimiento de las leyes aplicables.

---

## 🤝 Contribuir

1. Solicita acceso privado al repositorio.
2. Crea una rama: `git checkout -b feat/mi-mejora`.
3. Haz *commits* siguiendo [Conventional Commits](https://www.conventionalcommits.org/).
4. Abre un *Pull Request* describiendo el cambio.


Para reportar vulnerabilidades, ver `SECURITY.md`.

## Estado del proyecto

APU cuenta con una base funcional del dashboard y la API de identidad: sesiones
opacas, administración multi-tenant, recuperación y cambio de contraseña, MFA
TOTP obligatorio para roles administrativos y auditoría. La API permite crear
y renombrar familias, asignar tutores y consultar las familias autorizadas.
El [panel del cliente](dashboard/README.md#administración-de-familias) permite
gestionar familias y tutores por organización desde `/admin`. El
[panel del tutor](dashboard/README.md#panel-del-tutor) permite buscar y consultar
las familias asignadas desde `/familia`. En `/platform`, la sección **Planes**
permite cambiar el plan, pausar el acceso y probar pagos sin cobrar. Consulta
los [límites](docs/planes-comerciales.md) y las
[reglas comerciales](docs/suscripciones-facturacion.md). El panel y la API permiten emparejar y
revocar instalaciones de prueba con la [app de Android](android/README.md).

Consulta la [matriz de pruebas locales y criterios pendientes](docs/evidencia-mvp.md).
No debe utilizarse con datos reales de menores.

---

## 📄 Licencia

APU se distribuye bajo una licencia propietaria; el repositorio no concede
derechos de copia, modificación o redistribución. Ver [LICENSE](LICENSE).

---

<p align="center">
  Hecho en La Paz, Bolivia 🇧🇴 — <strong>APU</strong>.
</p>
