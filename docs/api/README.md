# Contrato de API

La API usa JSON y está versionada bajo `/api/v1`. El contrato formal se mantiene
en [OpenAPI](openapi.yaml). Están implementados salud, identidad, administración
de plataforma, familias, tutores, suscripciones con simulación local y
[emparejamiento y revocación](emparejamiento.md). Android permite la vinculación
manual y la aceptación independiente de [ubicación y zonas](ubicacion.md).
En local también se puede [compartir y retirar un informe diario](tiempo-de-uso.md).
El panel permite [proponer límites y horarios](limites-horarios.md) para
revisión en el teléfono. La aplicación elegida queda en el dispositivo.

## Convenciones

- `Content-Type: application/json`.
- IDs: UUID en formato canónico.
- Fechas: ISO 8601 UTC.
- Coordenadas: latitud y longitud como números; validar rangos.
- Listados: `items`, `page`, `page_size`, `next_cursor`.
- Errores:

```json
{
  "error": {
    "code": "invalid_request",
    "message": "La solicitud no es válida",
    "request_id": "req_ABCDEFGHIJKLMNOPQRSTUVWXYZ"
  }
}
```

`message` se puede mostrar al usuario. La respuesta incluye `X-Request-ID`
para localizar la solicitud en los registros técnicos. Los errores de la
API incluyen el mismo valor en `error.request_id`.

## Autenticación

- Los usuarios humanos reciben una cookie de sesión opaca `HttpOnly`; el servidor
  guarda únicamente su hash.
- Las operaciones que modifican la sesión requieren `X-CSRF-Token`.
- Login, activación, recuperación y verificación MFA son públicas pero requieren
  credenciales o retos de un solo uso. No existe registro público.
- Cada dispositivo usa su clave propia para acreditar las solicitudes
  [firmadas](emparejamiento.md), sin cookies del panel.
- El servidor responde `401` por credencial ausente/inválida y `403` por falta de
  autorización sobre el recurso.

## Acciones del operador

Invitar a una cuenta, retirar la invitación, cambiar su rol, modificar el estado de una cuenta u
organización y revocar sesiones requieren `currentPassword` en el cuerpo JSON.
Las rutas exigen sesión de operador con MFA y `X-CSRF-Token`. Se devuelve
`400` si falta la contraseña, `401` si falla y `429` al superar los intentos
permitidos. El cambio efectivo de rol cierra las sesiones de la cuenta.

El directorio `GET /platform/users` muestra `pendingInvitation` solo mientras
el enlace está vigente. Contiene el identificador de la invitación, la
organización, el rol y el vencimiento. El enlace se muestra una sola vez
al crearlo. La revocación usa el identificador de esa invitación concreta.
Devuelve `204` y libera la plaza incluso con el plan pausado. Devuelve `404`
si el enlace ya caducó, se retiró o se aceptó. Una orden antigua no afecta
a un nuevo enlace para el mismo destinatario.

## Suscripciones

Con el simulador habilitado, la respuesta de plataforma puede incluir
`recentSimulations`. Contiene hasta diez pruebas de esa organización con
`eventId`, `createdAt`, `amountMinor`, `currency` y `outcome`, en orden de
versión descendente. Se omite si no hay eventos, si el simulador está
deshabilitado o si consulta el cliente.

Las operaciones de escritura requieren MFA, cookie de sesión, CSRF,
`currentPassword` y la `version` obtenida en la última consulta. La ruta de
plataforma permite `action` con valores `change_plan` (requiere `planCode`),
`pause` y `resume`. Los códigos de plan son `basic`, `family` y `professional`.

Una simulación acepta un UUID `eventId`, `outcome` con valor `approved` o
`failed`, `amountMinor` entero positivo y `currency` de tres letras mayúsculas.
El reintento idéntico devuelve el estado actual. Las respuestas `409` distinguen
`event_conflict`, `subscription_changed`, `invalid_transition`,
`family_limit_reached`, `device_limit_reached` y `user_limit_reached`. La restricción de servicio devuelve
`403 subscription_inactive`. El contrato completo está en [OpenAPI](openapi.yaml).

## Familias y tutores

Usa como prefijo `/api/v1/tenants/{tenantId}`. Selecciona una membresía de
`GET /api/v1/auth/me`. El servidor comprueba la cuenta, el rol y la organización
activa para cada operación. Los roles internos de plataforma quedan excluidos.

| Método | Ruta relativa | Acceso | Resultado |
|---|---|---|---|
| GET | `/families` | Administración o tutor | Familias visibles en `items` |
| POST | `/families` | Administración | Familia creada, `201` |
| GET | `/families/{familyId}` | Administración o tutor asignado | Familia |
| PATCH | `/families/{familyId}` | Administración | Familia renombrada |
| GET | `/guardians` | Administración | Tutores activos asignables |
| GET | `/families/{familyId}/guardians` | Administración | Vínculos actuales, incluidos los inactivos |
| PUT | `/families/{familyId}/guardians/{userId}` | Administración | Asignación, `204` |
| DELETE | `/families/{familyId}/guardians/{userId}` | Administración | Desvinculación, `204` |

Administración corresponde a `tenant_owner` o `tenant_admin` con MFA en una
sesión válida. El rol `guardian` solo permite consultar familias asignadas en
esa organización. Una membresía ausente devuelve `403`. Una familia ajena o
inexistente devuelve `404`. Los UUID y nombres inválidos devuelven `400`.

1. Crea la familia con `POST` y un cuerpo como `{"name":"Familia de prueba"}`.
   Para renombrarla, envía el mismo formato en `PATCH`. Usa de 1 a 160 caracteres
   sin caracteres de control. El nombre debe tener contenido tras recortar espacios.
2. Obtén el `userId` en `GET /guardians`. La cuenta debe tener una membresía
   activa con rol `guardian`. Las invitaciones siguen en `/platform/invitations`.
3. Usa `PUT` o `DELETE` sin cuerpo. Las cuatro operaciones de escritura requieren
   la cabecera `X-CSRF-Token`. Desvincular conserva la cuenta y sus otros vínculos.
4. Comprueba el resultado con la sesión del tutor en `GET /families`. Si todavía
   no tiene familias asignadas, recibe `{"items":[]}`.

En el alta, la cabecera opcional `Idempotency-Key` acepta entre 8 y 128 letras
ASCII, dígitos, puntos, guiones o guiones bajos. Repetir la clave con el nombre
original normalizado, la misma cuenta y la misma organización devuelve la
familia actual con `200`, incluso si se renombró. Otro nombre devuelve `409`.
Sin clave, cada alta crea una familia independiente. Repetir un cambio sin
modificar el estado conserva el resultado y evita duplicar la auditoría.

## Idempotencia

Los envíos de datos y operaciones que crean comandos aceptan
`Idempotency-Key`. La misma clave con un payload diferente devuelve
`409 conflict`. Android además envía `event_id` por cada muestra.

## Recursos iniciales

| Método | Ruta | Autorización | Resultado |
|---|---|---|---|
| POST | `/auth/login` | pública | sesión |
| GET | `/auth/me` | usuario | identidad, rol, destino y vencimiento |
| POST | `/auth/session/renew` | usuario + CSRF + contraseña | rota las dos cookies y devuelve el vencimiento |
| POST | `/auth/logout` | usuario + CSRF | revoca la sesión |
| POST | `/auth/password/reset/request` | pública | respuesta uniforme y envío de enlace |
| POST | `/auth/password/reset/confirm` | token de un solo uso | cambia contraseña y revoca sesiones |
| POST | `/auth/password/change` | usuario + CSRF | reautentica, cambia contraseña y revoca sesiones |
| POST | `/auth/mfa/enroll` | reto después de contraseña | prepara TOTP |
| POST | `/auth/mfa/enroll/confirm` | reto + TOTP | activa MFA y entrega códigos de recuperación |
| POST | `/auth/mfa/verify` | reto + TOTP/recuperación | crea sesión con MFA verificado |
| GET | `/tenants/{tenantId}/subscription` | propietario o administrador | catálogo, plan, uso y permisos |
| POST | `/tenants/{tenantId}/subscription/cancel` | propietario | cancelar al cierre del periodo |
| GET | `/platform/tenants/{tenantId}/subscription` | operador | plan, uso agregado y estados |
| PATCH | `/platform/tenants/{tenantId}/subscription` | operador | cambiar plan, pausar o reanudar |
| POST | `/platform/tenants/{tenantId}/subscription/simulate` | operador en local o test | simular pago sin cobro |
| GET | `/platform/summary` | platform admin | resumen operativo |
| GET/POST | `/platform/tenants` | platform admin | lista o crea tenants |
| PATCH | `/platform/tenants/{id}/status` | platform admin + CSRF | cambia estado del tenant |
| GET | `/platform/users` | platform admin | lista usuarios y membresías |
| POST | `/platform/invitations` | platform admin + CSRF | invita o asigna usuario |
| PATCH | `/platform/users/{id}/status` | platform admin + CSRF | suspende o reactiva cuenta |
| POST | `/platform/users/{id}/sessions/revoke` | platform admin + CSRF | revoca sesiones activas |
| POST | `/platform/invitations/{invitationId}/revoke` | platform admin + CSRF | revoca la invitación pendiente |
| PATCH | `/platform/tenants/{tenantId}/users/{userId}` | platform admin + CSRF | cambia rol de membresía |
| GET | `/platform/audit` | platform admin | auditoría operacional |
| POST | `/tenants/{tenantId}/families/{familyId}/pairing-codes` | administración o tutor asignado | código temporal |
| GET/DELETE | `/tenants/{tenantId}/families/{familyId}/pairing-codes/{pairingId}` | emisor o administración para cancelar | estado o invalidación |
| POST | `/pairing/preview` | código temporal | organización y familia |
| POST | `/pairing/confirm` | dispositivo con firma y consentimiento | dispositivo vinculado |
| GET | `/tenants/{tenantId}/families/{familyId}/devices` | administración o tutor asignado | dispositivos de su familia |
| POST | `/tenants/{tenantId}/families/{familyId}/devices/{deviceId}/revoke` | administración del cliente | revocación con reautenticación |
| POST | `/devices/{deviceId}/status` | dispositivo con firma | consulta del vínculo |
| POST | `/devices/{deviceId}/disconnect` | dispositivo con firma | desvinculación voluntaria |

## Ubicación y geocercas

Para las rutas del panel, `{equipo}` representa
`/tenants/{tenantId}/families/{familyId}/devices/{deviceId}`. Se requiere
administración del cliente o un tutor asignado y CSRF en las mutaciones.
Consulta el [protocolo de firma y las condiciones de acceso](ubicacion.md).

| Método | Ruta | Resultado |
|---|---|---|
| POST | `{equipo}/location-consents` | Solicitud pendiente de respuesta |
| DELETE | `{equipo}/location-consents/{consentId}` | Cierre del permiso |
| GET | `{equipo}/locations` | Página de historial autorizado |
| WS | `{equipo}/locations/events` | Avisos de actualización sin coordenadas |
| POST | `{equipo}/geofences` | Zona centrada en una muestra |
| DELETE | `{equipo}/location-consents/{consentId}/geofences/{zoneId}` | Retirada de la zona y sus avisos |
| POST | `/devices/{deviceId}/location-consents/{consentId}/grant` | Aceptación firmada con zonas opcionales |
| POST | `/devices/{deviceId}/location-consents/{consentId}/withdraw` | Rechazo o retirada firmada |
| POST | `/devices/{deviceId}/locations` | Lote firmado e idempotente |

## Recursos pendientes

| Método | Ruta | Autorización | Resultado |
|---|---|---|---|
| PUT | `/devices/{id}/modules` | tutor | estado de módulos |
| GET | `/devices/{id}/events` | tutor | eventos derivados |
| POST | `/devices/{id}/commands` | tutor | comando con expiración |
| WS | `/ws` | tutor | eventos autorizados |

## Reglas para el contrato formal

Antes de escribir un endpoint:

1. definir request, response y errores en OpenAPI;
2. definir actor y comprobación de autorización;
3. definir idempotencia, límites y reintentos;
4. definir auditoría y retención;
5. agregar casos positivos y negativos a tests;
6. generar o revisar clientes tipados sin copiar modelos de base de datos.
