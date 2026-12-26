# Configuración por entorno

## Entornos

| Entorno | Datos | Propósito |
|---|---|---|
| local | sintéticos | desarrollo |
| CI | efímeros y sintéticos | validación automática |
| staging | sintéticos | pruebas integradas y smoke tests |
| producción | reales, restringidos | servicio operativo |

Cada entorno usa credenciales, claves, bases de datos y proyectos FCM
independientes. Nunca se reutilizan secretos entre entornos.

## Reglas

- La configuración se inyecta por variables de entorno o un gestor de secretos.
- La aplicación debe validar variables obligatorias al arrancar.
- No existen secretos ni valores de producción por defecto.
- `.env` y archivos de credenciales no se versionan.
- Los cambios de configuración se revisan y auditan como cambios de código.

## Variables mínimas

| Variable | Componente | Obligatoria | Descripción |
|---|---|---:|---|
| `APU_ENV` | API, migración, administración y mantenimiento | sí | `local`, `test`, `ci`, `staging` o `production`. El migrador independiente solo acepta los dos últimos |
| `APU_BILLING_SIMULATOR` | API | opcional | `true` solo en local o test, desactivado por defecto salvo Compose local |
| `APU_SUBSCRIPTION_GRACE` | API | opcional | gracia tras un fallo de pago de 0 a 720 horas, por defecto `72h` |
| `APU_HTTP_ADDR` | API | sí | dirección y puerto de escucha |
| `APU_DATABASE_URL` | API, migración, administración y mantenimiento | sí | Credencial separada por función. En staging y producción, cada destino TCP exige `sslmode=verify-full` y una autoridad de certificación de confianza |
| `APU_RUNTIME_ROLE` | Solo `apu-migrate` | sí | Nombre del [usuario de la API](despliegue.md#migraciones), por ejemplo `apu_app`. Nunca su contraseña |
| `APU_ALLOWED_ORIGIN` | API | sí | origen exacto autorizado para el dashboard |
| `APU_TRUSTED_PROXY_CIDRS` | API | no | lista de redes CIDR separadas por comas. Vacía por defecto. Solo se acepta una IP en `X-Forwarded-For` desde esos intermediarios. Ver [límites compartidos](limites-compartidos.md) |
| `APU_COOKIE_SECURE` | API | sí | exige cookies HTTPS; obligatorio en producción |
| `APU_SESSION_TTL` | API | sí | duración de la sesión humana (`12h` por defecto local) |
| `APU_MFA_ENCRYPTION_KEY` | API | staging y producción | clave de 32 bytes en base64 sin relleno, idéntica en todas las réplicas. Cifra secretos TOTP y permite derivar claves independientes para contadores y [avisos entre servidores](eventos.md#websocket) |
| `APU_PASSWORD_RESET_BASE_URL` | API | no | toma `APU_ALLOWED_ORIGIN` por defecto. En staging y producción debe coincidir con ese origen HTTPS. Se permite una barra final |
| `APU_EXPOSE_DEVELOPMENT_TOKENS` | API | solo local | permite mostrar el token de recuperación para pruebas locales |
| `APU_SMTP_ADDRESS` | API | producción | servidor y puerto SMTP con STARTTLS |
| `APU_SMTP_USERNAME` | API | según proveedor | usuario SMTP |
| `APU_SMTP_PASSWORD` | API | según proveedor | contraseña SMTP; siempre desde gestor de secretos |
| `APU_SMTP_FROM` | API | producción | remitente válido de recuperación |
| `APU_FIELD_ENCRYPTION_KEY` | API | ubicación e informes de uso en laboratorio | 32 bytes aleatorios en Base64 sin relleno, distintos de MFA |
| `APU_FCM_CREDENTIALS` | API | producción | referencia al secreto FCM |
| `NEXT_PUBLIC_API_BASE_URL` | dashboard | sí | URL pública de la API |
| `APU_INTERNAL_API_URL` | dashboard SSR | sí | URL interna de la API accesible desde el servidor Next.js |
| `APU_ANDROID_API_BASE_URL` | Android | para distribución | URL HTTPS terminada en `/api/v1` al compilar. En depuración se usa `http://127.0.0.1:8081/api/v1` por defecto |

En staging y producción se exige HTTPS en los orígenes, cookies seguras,
SMTP con remitente válido y una clave MFA distinta de la local. Solo local
y test admiten exponer tokens de recuperación. FCM queda pendiente. Sin clave
de campos se puede retirar una autorización existente. Para activar el mapa,
sigue la [guía de ubicación y custodia de la clave](api/ubicacion.md).

Los nombres son el contrato inicial. Cada aplicación debe incluir un
`.env.example` sin valores reales y documentar variables adicionales junto con
su tipo, valor permitido y responsable.

El comando `apu-admin` requiere temporalmente `APU_BOOTSTRAP_EMAIL`,
`APU_BOOTSTRAP_NAME` y `APU_BOOTSTRAP_PASSWORD`. No se guardan en `.env`; deben
eliminarse del entorno inmediatamente después de crear el primer administrador.

## Rotación

Rotar secretos inmediatamente ante exposición y de forma periódica según la
política operativa. La rotación debe soportar una ventana de transición cuando
la validación de tokens o cifrado lo requiera. Registrar fecha, responsable,
alcance y resultado, nunca el valor del secreto.
