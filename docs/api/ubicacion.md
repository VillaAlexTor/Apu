# Ubicación, mapa y zonas de aviso

## Puesta en marcha

La ubicación utiliza las migraciones 00009 a 00012. Para habilitarla
define `APU_FIELD_ENCRYPTION_KEY` en el servicio backend. Se necesitan 32 bytes
aleatorios en Base64 estándar sin relleno. Debe ser distinta de la clave MFA.
Una clave vacía deshabilita solicitudes y lecturas. El teléfono conserva la
posibilidad de retirar el permiso. Guarda la clave de forma segura junto con
el procedimiento de recuperación. Sustituirla sin migrar los datos impide
descifrar los registros anteriores.

En un entorno local de pruebas con Node.js, el siguiente comando genera un
valor de una sola vez. Guárdalo en el archivo privado `.env` y evita incluirlo
en el historial del repositorio. No reemplaces una clave que ya tenga datos.

```sh
node -e "console.log(require('node:crypto').randomBytes(32).toString('base64').replace(/=+$/, ''))"
```

Entra en `/familia` o `/admin` y selecciona una familia y un teléfono vinculado.
Pulsa **Solicitar ubicación**. En Android, pulsa **Comprobar vínculo**, revisa los
destinatarios y el plazo, selecciona si también aceptas las zonas y concede los
permisos. El teléfono permite rechazar, detener o desvincular. Las pruebas deben
usar instalaciones y datos sintéticos.

## Operaciones del panel

El prefijo de los recursos del panel es
`/api/v1/tenants/{tenantId}/families/{familyId}/devices/{deviceId}`.
Se requiere una sesión de administración del cliente o de tutor asignado.
Las modificaciones requieren `X-CSRF-Token`. El operador de plataforma queda
excluido. El servidor comprueba la pertenencia y el plan en la misma transacción
que protege el acceso a los datos.

| Método | Sufijo | Efecto |
|---|---|---|
| POST | `/location-consents` | Solicita autorización. No acepta cuerpo. Devuelve 201 y el ID pendiente. |
| DELETE | `/location-consents/{consentId}` | Cancela la solicitud o detiene la ubicación y elimina zonas y avisos. |
| GET | `/locations?limit=30` | Devuelve la página más reciente, el consentimiento y, cuando corresponda, las zonas y hasta 25 avisos. |
| GET | `/locations?day=2026-12-23` | Filtra puntos y avisos por día de captura en Bolivia. |
| WS | `/locations/events` | Notifica cambios con el texto `refresh`. |
| POST | `/geofences` | Crea una zona centrada en un evento vigente. |
| DELETE | `/location-consents/{consentId}/geofences/{zoneId}` | Elimina una zona junto con sus avisos. |

`limit` acepta de 1 a 100. El cursor `next_cursor` aporta `captured_at` UTC
y `event_id`. Para retroceder usa `before` y `event_id` juntos y conserva
`day` si se indicó. La fecha se interpreta en `America/La_Paz` desde
medianoche hasta justo antes de la siguiente. En el panel, selecciona
**Fecha en Bolivia** y pulsa **Ver día**. **Ver todo** vuelve al historial
completo permitido. El orden es
descendente por captura e ID. `retainedAfter` marca el límite inferior exclusivo
de la ventana vigente en el servidor. El panel descarta puntos anteriores
al actualizar. No se mezclan autorizaciones sucesivas. Si falla
la auditoría tampoco se entrega la respuesta. Los datos sensibles llevan
`Cache-Control: no-store`.

Cuando hay muestras, la primera página incluye `latest.receivedAt`, la hora
en que llegó el punto de captura más reciente de esa consulta. Se marca
`latest.stale` a partir de cinco minutos desde su captura. La marca solo
describe la antigüedad del punto. No acredita que el teléfono siga conectado.

El WebSocket exige la misma sesión, el origen exacto del panel y una solicitud
o autorización vigente. Revalida los permisos antes de notificar y cada 25
segundos. Ubicación y tiempo de uso comparten un máximo de 120 intentos
de apertura por usuario en cinco minutos entre todos los servidores.
Todas las instancias comparten seis conexiones activas por usuario.
Cada proceso admite 2.048 en total.
El aviso nunca contiene coordenadas. El panel vuelve a leer por HTTP y, si se
pierde la conexión, recurre a consultas periódicas. Los
[avisos entre servidores](../eventos.md#websocket) usan PostgreSQL.

## Autorización de Android

Se utiliza la clave de la instalación creada durante el
[emparejamiento](emparejamiento.md). Todas las rutas del teléfono están bajo
`/api/v1/devices/{deviceId}`. `POST /status` devuelve el estado de ubicación
`off`, `pending`, `active` o `paused` cuando el módulo está disponible.

- `POST /location-consents/{consentId}/grant` recibe `timestamp`, `nonce` y
  `signature`. La acción firmada es `grant`. Solo si se habilitan zonas, envía
  también `geofences: true` y firma la acción `grant-zones`.
- `POST /location-consents/{consentId}/withdraw` utiliza la acción `withdraw`.
  Sirve para rechazar y para retirar el permiso, incluso con el plan suspendido.
- `POST /locations` utiliza `upload` y las cabeceras descritas a continuación.

Cada campo firmado ocupa una línea UTF-8 con LF entre campos y sin salto final.
Se firma ECDSA P-256 con SHA-256. La firma DER se codifica en Base64 estándar.

```text
apu-device-v1
location-v1
<consent_id>
<acción>
<device_id>
<timestamp en segundos Unix>
<nonce UUID>
```

En los lotes se intercalan dos líneas después de `upload`, primero el UUID
`Idempotency-Key` y luego SHA-256 hexadecimal minúsculo del cuerpo JSON exacto.
Se envían `X-APU-Consent`, `X-APU-Nonce`, `X-APU-Timestamp` y `X-APU-Signature`.
Los reintentos conservan la clave y los bytes originales, con nonce, hora y
firma nuevos. La API confirma con 202 y sin cuerpo. Un lote diferente con la
misma clave, o un evento repetido con otros valores, devuelve 409 y revierte
todas las inserciones. El comprobante autenticado conserva su vigencia al
menos 24 horas. Los eventos también tienen unicidad por dispositivo.

```json
{
  "samples": [
    {
      "event_id": "11111111-1111-4111-8111-111111111111",
      "captured_at": "2026-01-01T00:00:00Z",
      "latitude": 0,
      "longitude": 0,
      "accuracy_m": 35
    }
  ]
}
```

La fecha ilustrativa debe reemplazarse por una captura posterior al permiso.
Se admiten de 1 a 100 puntos por lote, hasta 64 KiB, con un adelanto máximo
de cinco minutos y precisión de 0 a 100 000 metros. El servidor normaliza
las fechas a microsegundos UTC. Los campos duplicados, desconocidos o con
mayúsculas distintas invalidan el lote. El plazo se fija al solicitar el
permiso y solo se acorta si baja el plan. Para ampliar el plazo se requiere
un permiso nuevo. Los plazos son 7, 30 y 90 días. La lectura
aplica el filtro inmediatamente. La eliminación física requiere ejecutar
[apu-maintenance](../docker.md#limpieza-de-credenciales-vencidas).

## Geocercas

Se requiere el consentimiento explícito para zonas. El panel envía
`consentId`, `eventId`, `name` y `radius`. El centro se obtiene del historial
autorizado. Se aceptan nombres de hasta 60 caracteres y radios de 100 a
5000 metros. El nombre y el círculo se cifran, al igual que cada muestra,
con AES-256-GCM y datos asociados al ámbito y al identificador del registro.

Solo se evalúan nuevas capturas posteriores a la creación de la zona.
Una lectura que toca el límite con su intervalo de precisión no establece
el estado. La primera lectura fiable fija la referencia. Los cambios
posteriores generan `geofence.entered` o `geofence.exited`. Las muestras
tardías se conservan en el historial sin retroceder el estado confirmado.
Los avisos caducan con la muestra que los originó. Una zona puede seguir
definida aunque su punto de referencia haya caducado. Los planes admiten 3, 10
y 50 zonas por organización. El cierre del permiso elimina las zonas.

## Mapa y cobertura

Las calles y cursos de agua proceden de
[OpenStreetMap](https://www.openstreetmap.org/copyright) mediante el
[extracto de Bolivia de Geofabrik](https://download.geofabrik.de/south-america/bolivia.html).
Consulta las [condiciones de las capas](../../dashboard/public/atlas/NOTICE.txt).
El navegador solicita al servidor de APU una capa urbana completa y dibuja
el mapa en memoria. Los nombres de los archivos indican la ciudad. Evita
registrar esas solicitudes junto a identidades. No se consulta a un proveedor
externo con coordenadas ni números de tesela.

Se incluyen áreas urbanas de La Paz y El Alto, Cochabamba, Santa Cruz de la
Sierra, Sucre, Oruro, Potosí, Tarija, Trinidad y Cobija. La cobertura depende
del extracto. Fuera del área disponible se usa la cuadrícula de referencia.

Para regenerar las capas, usa un entorno temporal de Python 3.12 con
`osmium==4.2.0` y libexpat. Descarga el PBF público de Bolivia y ejecuta,
desde `dashboard`, `python scripts/build_atlas.py bolivia-latest.osm.pbf`.
Comprueba las áreas y conserva el aviso de atribución al redistribuirlas.
