# Ejecución local con Docker

Esta guía permite iniciar el frontend, el backend o todo APU usando imágenes
separadas. Los valores incluidos son exclusivamente para desarrollo local y no
deben reutilizarse en producción.

Para probar TLS, WebSocket y la caída de dos réplicas, usa el
[laboratorio de HAProxy](balanceador.md). Tiene redes y volúmenes propios
y funciona sin publicar puertos en el equipo.

## Estado actual

- El panel incluye acceso, seguridad, plataforma, administración y vista del tutor.
- La API Go gestiona identidad, MFA TOTP, organizaciones, familias, suscripciones,
  emparejamiento de dispositivos y auditoría.
- PostgreSQL aplica las migraciones al arrancar la API.
- La [app Android](../android/README.md) se compila por separado.

## Requisitos

- Docker Desktop o Docker Engine con Docker Compose.
- Puertos libres: `3001`, `8081` y `5433`.

Comprueba la instalación:

```bash
docker --version
docker compose version
```

## Configuración opcional

Compose publica los tres puertos en `127.0.0.1`. Las credenciales de ejemplo,
los enlaces de activación y el simulador se reservan para desarrollo en el equipo local.
Para cambiar puertos o
credenciales de desarrollo, copia `.env.example` como `.env` en la raíz:

```powershell
Copy-Item .env.example .env
```

En Bash:

```bash
cp .env.example .env
```

El archivo `.env` está ignorado por Git. No guardes secretos reales en el
repositorio ni uses `apu_local_only` fuera de tu equipo.

## 1. Encender solo el frontend

El frontend puede ejecutarse solo para revisar la composición, pero login,
recuperación y MFA necesitan la API:

```bash
docker compose up --build dashboard
```

Abre <http://localhost:3001>. Para detenerlo, usa `Ctrl+C` y después:

```bash
docker compose down
```

Alternativa sin Compose:

```bash
docker build -t apu-dashboard ./dashboard
docker run --rm -p 127.0.0.1:3001:3000 apu-dashboard
```

## 2. Encender el backend

El backend necesita PostgreSQL. Compose inicia automáticamente la base de
datos al solicitar el servicio `backend`:

```bash
docker compose up --build backend
```

Comprueba sus endpoints:

```bash
curl http://localhost:8081/healthz
curl http://localhost:8081/readyz
curl http://localhost:8081/api/v1
```

En PowerShell también puedes usar:

```powershell
Invoke-RestMethod http://localhost:8081/healthz
Invoke-RestMethod http://localhost:8081/readyz
Invoke-RestMethod http://localhost:8081/api/v1
```

Para ejecutar la imagen del backend sin Compose, primero debes proporcionar
una URL de PostgreSQL accesible desde el contenedor:

```bash
docker build -t apu-backend ./backend
docker run --rm -p 127.0.0.1:8081:8080 \
  -e APU_ENV=local \
  -e APU_HTTP_ADDR=:8080 \
  -e APU_DATABASE_URL=postgres://apu:password@host.docker.internal:5432/apu?sslmode=disable \
  apu-backend
```

## 3. Encender todo el stack

Desde la raíz del repositorio:

```bash
docker compose up --build
```

### Crear el primer administrador

La API no expone registro público. Después de iniciar PostgreSQL, crea el
primer `platform_admin` con el comando administrativo incluido en la imagen:

```powershell
$env:APU_BOOTSTRAP_EMAIL = "admin@apu.local"
$env:APU_BOOTSTRAP_NAME = "Administrador APU"
$env:APU_BOOTSTRAP_PASSWORD = "cambia-esta-clave-local"
docker compose run --rm `
  -e APU_BOOTSTRAP_EMAIL `
  -e APU_BOOTSTRAP_NAME `
  -e APU_BOOTSTRAP_PASSWORD `
  backend /usr/local/bin/apu-admin
Remove-Item Env:APU_BOOTSTRAP_EMAIL, Env:APU_BOOTSTRAP_NAME, Env:APU_BOOTSTRAP_PASSWORD
```

La contraseña debe tener al menos 15 caracteres. El comando falla si el email
ya existe y registra la creación en `audit_log`. No incluyas estas variables en
`.env` ni en el historial del repositorio.

Después, abre <http://localhost:3001> e inicia sesión. El primer acceso obliga
a registrar TOTP y guardar los códigos de recuperación; luego el backend
responderá con el destino autorizado `/platform`. Desde ese dashboard puedes crear la
primera organización, invitar a su propietario y copiar el enlace de activación
de un solo uso.

### Probar planes sin cobrar

1. En `/platform`, abre **Planes** y selecciona la organización de prueba.
   Verás el periodo Familiar de 14 días, los límites y el uso actual.
2. Cambia el plan o utiliza **Simular pago**. Confirma con tu contraseña.
   El resultado afecta al acceso de esa organización. Usa datos de prueba.
3. Con el propietario, consulta **Ver plan** en `/admin` y prueba la
   cancelación al final del periodo. El tutor usa `/familia`.

El simulador usa importes ficticios y no envía datos a proveedores de pago.
Puedes deshabilitarlo con `APU_BILLING_SIMULATOR=false`. La gracia de lectura
tras un fallo se configura con `APU_SUBSCRIPTION_GRACE` (por defecto `72h`).
Tras modificar estas variables, ejecuta `docker compose up -d backend`.

Servicios disponibles:

| Servicio | Dirección | Propósito |
|---|---|---|
| Dashboard | <http://localhost:3001> | Login web de APU |
| API | <http://localhost:8081/api/v1> | API Go de identidad y sesiones |
| Salud API | <http://localhost:8081/healthz> | Proceso disponible |
| Readiness API | <http://localhost:8081/readyz> | PostgreSQL disponible para escritura con permisos sobre `attempt_windows` |
| PostgreSQL | `localhost:5433` | Base local de desarrollo |

Para ejecutarlo en segundo plano:

```bash
docker compose up --build -d
docker compose ps
docker compose logs -f
```

Para apagar sin borrar los datos:

```bash
docker compose down
```

Para apagar y borrar también la base local, ejecuta conscientemente:

```bash
docker compose down --volumes
```

Ese último comando elimina el volumen `postgres-data`; no se puede recuperar
desde Docker después de eliminarlo.

## Desarrollo sin Docker

### Backend Go

PowerShell:

```powershell
cd backend
$env:APU_ENV = "local"
$env:APU_HTTP_ADDR = ":8081"
$env:APU_DATABASE_URL = "postgres://apu:apu_local_only@localhost:5433/apu?sslmode=disable"
go run ./cmd/apu-api
```

Bash:

```bash
cd backend
APU_ENV=local \
APU_HTTP_ADDR=:8081 \
APU_DATABASE_URL='postgres://apu:apu_local_only@localhost:5433/apu?sslmode=disable' \
go run ./cmd/apu-api
```

### Frontend Next.js

```bash
cd dashboard
pnpm install
pnpm dev
```

## Comandos de diagnóstico

```bash
docker compose config
docker compose ps
docker compose logs backend
docker compose logs dashboard
docker compose logs postgres
```

Si cambias `NEXT_PUBLIC_API_BASE_URL`, reconstruye el dashboard porque las
variables `NEXT_PUBLIC_*` se incorporan durante el build:

```bash
docker compose build --no-cache dashboard
docker compose up -d dashboard
```

## Recuperación por correo

En local, Compose expone el enlace de prueba dentro de la pantalla de
recuperación. En producción configura `APU_SMTP_ADDRESS`, `APU_SMTP_FROM` y las
credenciales del proveedor; la API exige STARTTLS y rechaza
`APU_EXPOSE_DEVELOPMENT_TOKENS=true`. Genera una clave independiente de 32 bytes
para `APU_MFA_ENCRYPTION_KEY` y almacénala en el gestor de secretos.

## Limpieza de credenciales vencidas

La imagen del backend incluye `apu-maintenance`. Con las migraciones ya
aplicadas y el servicio en ejecución, consulta primero las cantidades.

```bash
docker compose exec -T backend apu-maintenance --batch-size=500
```

Para aplicar la eliminación en la base seleccionada, ejecuta el comando con
`--apply` solo después de revisar el entorno y los recuentos.

```bash
docker compose exec -T backend apu-maintenance --batch-size=500 --apply
```

El límite es por categoría y admite de 1 a 1000 filas. El valor predeterminado
es 500. Por defecto procesa un lote y termina. Si se alcanza el límite, vuelve
a consultar los recuentos y continúa con el siguiente lote cuando corresponda.
Las sesiones, los desafíos de segundo factor, los enlaces de recuperación,
los códigos de vinculación y los identificadores de solicitudes firmadas solo
son elegibles si vencieron hace más de una hora. Las cuentas, claves de MFA,
códigos de recuperación, invitaciones, dispositivos, pagos y auditoría se
conservan. El comando no ejecuta migraciones.

Desde la migración 00009 también se procesan las muestras de ubicación.
La categoría `location_samples` aplica el límite del plan vigente desde la
captura, incluso en suscripciones suspendidas. El plazo es de 7 días para
Básico, 30 para Familiar y 90 para Profesional. El margen de una hora de las
credenciales no se aplica a las ubicaciones. El plazo nunca aumenta para
una solicitud anterior. Los comprobantes `location_batches` vencen a las
24 horas y se eliminan tras la hora adicional de margen.

Desde la migración 00013, `usage_reports` elimina los informes anteriores
a los siete días de calendario vigentes en Bolivia. El proceso funciona
también en planes pausados y con el módulo deshabilitado. No necesita la
clave de cifrado. La consulta excluye las filas caducadas aunque el proceso
todavía no se haya ejecutado.

Con `00014`, `limit_proposals` cuenta propuestas eliminadas tras 24 horas.
Su eliminación es independiente de los siete días de informes y de las
reglas que se hayan guardado en el teléfono.

Desde `00015` el mantenimiento también cuenta los registros vencidos de
`attempt_windows`. Cada minuto la API limpia por su cuenta hasta 1.000
contadores vencidos por instancia, incluso sin el perfil de mantenimiento.
Esta tarea automática solo actúa sobre esa tabla. Para desplegar en varios
servidores, sigue la [guía de límites compartidos](limites-compartidos.md).

La salida JSON `maintenance.batch` indica si se aplicó el lote, su duración,
el límite y los recuentos por categoría. El código de salida es 0 en caso
de éxito, 1 si falló la operación y 2 si la configuración es inválida. Un lote
con eliminaciones genera un evento `maintenance.expired_removed` sin
identificadores personales. Consulta [la política técnica](base-datos.md#limpieza-de-credenciales-temporales).

### Limpieza periódica opcional

El perfil `retention` está desactivado de forma predeterminada. Después
de verificar la base de destino y la vista previa, el siguiente comando
**inicia eliminaciones reales de registros vencidos** en esa base. El proceso
espera a que la API termine de migrar. Solo recibe la conexión a PostgreSQL.

```bash
docker compose --profile retention up -d --build retention
docker compose --profile retention logs --tail=10 retention
docker compose --profile retention stop retention
```

Cada ciclo procesa hasta doce lotes de mil filas por categoría y espera
cinco minutos antes del siguiente. Si `at_limit` sigue activo, comprueba el
retraso acumulado. El servicio sale ante un error y Compose limita los
reinicios automáticos a tres. Supervisa errores y ausencia de actividad.

Para observar la programación sin eliminar nada usa
`docker compose exec -T backend apu-maintenance --interval=5m`. Admite
intervalos de un minuto a 24 horas. La vista previa se limita a un lote
por ciclo. Sin el perfil hay que ejecutar la purga desde otro programador.
