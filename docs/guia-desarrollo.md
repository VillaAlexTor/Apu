# Guía de desarrollo

## Requisitos locales

- Go 1.26.12.
- Node.js 24 LTS y pnpm 10.33.3.
- PostgreSQL 18 o Docker.
- Git.

## Preparación

```bash
git clone <URL-PRIVADA-DEL-REPOSITORIO>
cd Apu
docker compose up -d postgres
```

La guía completa para ejecutar servicios individuales o todo el stack está en
[`docker.md`](./docker.md).

Compose toma los valores locales del archivo `.env` en la raíz si existe.
Consulta [las variables de ejemplo](../.env.example). Los archivos `.env`, claves Firebase,
keystores y credenciales nunca se versionan.

## Flujo diario

```bash
# Backend desde la raíz del repositorio, con la base local de ejemplo
cd backend
go test ./...
APU_ENV=local APU_HTTP_ADDR=:8081 APU_BILLING_SIMULATOR=true \
APU_DATABASE_URL='postgres://apu:apu_local_only@localhost:5433/apu?sslmode=disable' \
go run ./cmd/apu-api

# Dashboard desde la raíz, en otra terminal
cd dashboard
pnpm install
pnpm lint
pnpm dev
```

El [recorrido de navegador con Docker](../dashboard/README.md#prueba-de-extremo-a-extremo)
se ejecuta con `pnpm test:compose` desde `dashboard/`. Incluye una instalación
simulada. Para probar la vinculación con Keystore en un emulador o teléfono
sigue la [guía de Android](../android/README.md).

## Pruebas de integración con PostgreSQL

Desde `backend/`, configura `APU_TEST_DATABASE_URL` con una URL de PostgreSQL
de pruebas, por ejemplo `postgres://usuario:clave@localhost:5433/postgres?sslmode=disable`.
La cuenta de pruebas necesita permiso para crear bases. Ejecuta
`go test -race -count=1 -v ./...`.

Cada prueba crea una base temporal con nombre aleatorio, aplica las migraciones
y elimina esa base al terminar. Las pruebas cubren el aislamiento por familia,
los cupos concurrentes, los permisos de facturación, los pagos simulados y la
migración de organizaciones anteriores. Sin la variable, Go omite la integración
y ejecuta las pruebas unitarias.

En un clúster desechable con permiso para crear y retirar roles, habilita
`APU_TEST_DATABASE_ROLES=true` para probar además una cuenta de API temporal.
La prueba usa una base nueva, comprueba los permisos y elimina primero la
base y luego el rol. CI la activa en el servicio efímero de PostgreSQL.

El flujo de GitHub Actions en `.github/workflows/quality.yml` ejecuta las pruebas
con PostgreSQL 18, el análisis estático y de dependencias, la búsqueda de secretos,
la validación de OpenAPI, la compilación del panel y las pruebas de navegador.
Otro trabajo prepara Gradle y compila los APK Android y sus pruebas instrumentadas
en etapas separadas. Ante un error transitorio de red al descargar dependencias
se permite un segundo intento. Los errores de compilación y las pruebas fallidas
detienen la etapa. El trabajo ejecuta
las pruebas unitarias, Android Lint de las cuatro variantes, la comprobación
de permisos y firma de depuración de los [APK finales](../android/scripts/verify-apks.sh)
y los ensayos del paquete de laboratorio, el diagnóstico USB y los
controles del guion de emuladores con ADB simulado. Las pruebas en emuladores y
[teléfonos físicos](pruebas-ubicacion-android.md) se ejecutan aparte.
El flujo de navegador usa un operador temporal y un entorno sin credenciales del proyecto.

## Migraciones

1. Crear una migración numerada y reversible.
2. Actualizar el modelo y repositorio en el mismo cambio.
3. Probar desde base vacía y desde la última versión.
4. Documentar impacto, índices y retención.
5. No editar una migración ya aplicada.

## Ramas y commits

- `main`: rama protegida y desplegable.
- `feat/<nombre>`: funcionalidad.
- `fix/<nombre>`: corrección.
- `docs/<nombre>`: documentación.
- Commits con Conventional Commits.
- Pull request privado con pruebas, impacto de datos y riesgos.

## Datos de desarrollo

Usar únicamente datos sintéticos. No copiar emails, coordenadas, tokens,
capturas ni bases de datos reales al entorno local.

## Checklist antes de solicitar revisión

- formato y lint;
- tests unitarios e integración afectados;
- migraciones verificadas;
- OpenAPI actualizado;
- autorización y auditoría cubiertas;
- logs sin datos sensibles;
- documentación y variables de entorno actualizadas.
