# Tiempo de uso en pruebas

## Alcance y consentimiento

La app de Android 0.4.0 de depuración permite preparar un informe puntual de
hoy o ayer, en hora de Bolivia. La API 0.12.0 habilita el envío y la lectura
solo con `APU_ENV` en `local`, `test` o `ci` y una
[clave de campos configurada](ubicacion.md). Aplica las migraciones hasta
`00014` para incluir las [propuestas de límites y horarios](limites-horarios.md).
El ensayo se limita a cuentas y dispositivos de laboratorio. El permiso de
uso se declara únicamente en el manifiesto de depuración.

Al tocar **Tiempo de uso** se explica qué se puede leer. La persona habilita
el acceso especial en Ajustes de Android. La aprobación del sistema permite
consultar eventos en el teléfono. Cada envío exige revisar los datos y pulsar
**Compartir este informe**. Se muestran la familia, la organización y el plazo.
Los detalles por aplicación y el estado del teléfono están desmarcados por
defecto y se eligen por separado. Cambiar de aplicación descarta la vista
previa. No se guardan los eventos, el borrador ni una cola para reenviar.

La opción **Definir una meta diaria** admite de 1 a 1440 minutos. Se
compara con el informe de hoy en el teléfono. Si hay intervalos ausentes
no se da por libre el tiempo desconocido. La meta se almacena en un
archivo privado excluido de las copias del sistema y asociado al vínculo.
Se puede quitar desde la app y se elimina al limpiar el vínculo local.
No se envía al servidor ni activa alarmas, bloqueos o consultas automáticas.

El informe diario reemplaza el anterior de esa fecha. **Borrar mis informes**
elimina todos los informes de ese vínculo al confirmar la operación en el
servidor. Funciona aunque se haya retirado el permiso de uso o el plan esté
pausado. Desvincular borra los informes de la base activa en la misma
transacción. Retirar el permiso en Android impide preparar otro informe y
no elimina los ya enviados. Si se pierde la respuesta hay que comprobar el
vínculo. La app no confirma un borrado sin respuesta del servidor.

## Qué representa el tiempo

- En Android 9 o posterior, [UsageStatsManager](https://developer.android.com/reference/android/app/usage/UsageStatsManager#queryEvents(long,long))
  se consulta una vez al solicitar la vista previa. El intervalo empieza a
  medianoche de `America/La_Paz` y termina al iniciar la consulta o a la
  medianoche siguiente, con extremo final excluido.
- Los [eventos de Android](https://developer.android.com/reference/android/app/usage/UsageEvents.Event)
  de pantalla interactiva y reposo estiman el tiempo de pantalla, incluso con
  bloqueo. Se suman milisegundos y se trunca a minutos completos al terminar.
  Una sesión abierta al inicio del día puede estar incompleta. Un apagado sin
  inicio, un reinicio o eventos desordenados marcan el informe como parcial.
  Sin un inicio observable no se genera el informe. Un intervalo observado
  menor a un minuto sí puede aparecer como cero.
- El desglose opcional toma hasta cinco etiquetas visibles con al menos un
  minuto de actividad mientras la pantalla está activa. Las ventanas
  simultáneas pueden solaparse. Se omiten nombres repetidos, invisibles o
  inválidos. No se piden todas las aplicaciones instaladas. El resumen
  tampoco contiene clases de actividad, notificaciones ni contenido de uso.
- Para hoy se puede añadir una lectura de la
  [batería](https://developer.android.com/reference/android/os/BatteryManager#BATTERY_PROPERTY_CAPACITY)
  y del [estado de red](https://developer.android.com/develop/connectivity/network-ops/reading-network-state)
  en ese instante. Incluye porcentaje, indicador de carga, conexión validada
  por Android, sin verificar o sin red activa, y la hora al minuto. Se omite
  si no se puede obtener. No se transmiten IP, SSID, operador ni tipo de red.
  Una lectura aislada no sirve para calcular el consumo de la aplicación.
- El panel suma los informes disponibles de hoy y de los seis días anteriores.
  Indica cuántos días se compartieron y distingue los vacíos de cero minutos.
  No se extrapolan los días sin informe ni se mide atención o bienestar.

## Contrato HTTP

Las rutas se expresan bajo `/api/v1`. Véase [OpenAPI](openapi.yaml).
La instalación conoce `usage.available` y `usage.revision` al vincularse y
al consultar el estado firmado. `hasReports` ausente equivale a falso.
El listado del panel expone solo la disponibilidad del módulo.

| Método y ruta | Autorización y efecto |
|---|---|
| `GET /tenants/{tenantId}/families/{familyId}/devices/{deviceId}/usage` | Sesión del propietario, administrador o tutor asignado. Requiere lectura en el plan. Devuelve `today` y `days` en orden descendente, con `sharedAt`. No admite parámetros. |
| `GET /tenants/{tenantId}/families/{familyId}/devices/{deviceId}/usage/events` | WebSocket con la misma autorización y origen exacto. Solo envía `refresh`. La app web debe volver a consultar por HTTP. |
| `POST /devices/{deviceId}/usage` | Firma de la instalación vigente y escritura permitida por el plan. Devuelve 204 al guardar o reconocer un reintento idéntico. |
| `POST /devices/{deviceId}/usage/erase` | Firma de la instalación vigente. Elimina sus informes y avanza la revisión. Devuelve 204. |

Ejemplo sintético del cuerpo de envío, limitado a 8192 bytes UTF-8.

```json
{
  "day": "2026-12-23",
  "minutes": 92,
  "partial": false,
  "apps": [{"name": "Lectura", "minutes": 31}],
  "snapshot": {
    "observedAt": "2026-12-23T16:20:00Z",
    "batteryPercent": 84,
    "charging": false,
    "internet": "validated"
  }
}
```

`apps` es obligatorio y puede ser `[]`. Para omitir el estado no se incluye
`snapshot`. La fecha debe ser hoy o ayer según el servidor. Los minutos no
pueden superar el tiempo transcurrido ni 1440. Cada aplicación debe tener un
nombre imprimible de 1 a 60 caracteres y entre 1 y el total de minutos.
Se ordenan por duración descendente. El estado debe corresponder a ese día,
tener una antigüedad máxima de 15 minutos y no adelantarse más de cinco.
Se admiten `validated`, `unverified` u `offline`.

Ambas operaciones envían `X-APU-Revision` en decimal canónico. Se usa la
[clave de la instalación](emparejamiento.md) para firmar ECDSA P-256 con
SHA-256, separando campos por LF, sin LF final. La firma se codifica como
DER en Base64 estándar. Los campos externos son `apu-device-v1`, la acción
multilínea, el UUID del teléfono, los segundos Unix y el UUID de un solo uso.
El margen del reloj es de cinco minutos.

- Envío con `Content-Type: application/json`, `Idempotency-Key` (UUID del
  informe), `X-APU-Timestamp`, `X-APU-Nonce` y `X-APU-Signature`. La acción
  consta de `usage-v1`, `share`, revisión, UUID del informe y SHA-256 de los
  bytes exactos en hexadecimal minúsculo, cada uno en una línea.
- Borrado con cuerpo `{timestamp, nonce, signature}`. La acción consta de
  `usage-v1`, `erase` y revisión en líneas separadas.
- La revisión aumenta una vez por cambio confirmado. Tras sustituir o borrar,
  una solicitud preparada con la revisión anterior no puede restaurar el
  contenido. Solo se reconoce un reintento si aún existe el mismo identificador
  con los mismos bytes y se firma con un nonce nuevo.
- Respuestas de error relevantes incluyen 400 por datos inválidos, 401 por
  prueba inválida o repetida, 403 por falta de acceso, 404 por recurso fuera
  del ámbito de lectura, 409 por conflicto, 413 por exceso de tamaño y 429 por
  exceso de solicitudes. No se devuelve el contenido rechazado.

## Amenazas y controles

| Riesgo | Control y límite |
|---|---|
| Lectura por otra organización, tutor retirado u operador | Se revalidan membresía, asignación, plan y dispositivo. El operador no recibe estas entradas en su auditoría. Las lecturas registran `usage.read` y fallan si el registro falla. |
| Informe alterado, repetido o enviado tarde | Firma del cuerpo y de la revisión, nonce, bloqueo transaccional del vínculo y sustitución por día. La firma identifica la instalación y no garantiza que el reloj o el teléfono sean fiables. |
| Exposición de la base o intercambio de filas | AES-GCM con clave derivada por HKDF y dominio independiente. Se autentican organización, familia, dispositivo, UUID y día. Quedan visibles identificadores, fecha, instante de envío, tamaño y versión de consentimiento. |
| Filtración a terceros | Sin SDK de analítica ni envío en segundo plano. Respuestas `no-store`. Se cierra el informe al ocultar la pestaña, abandonar la página o recibir el evento `offline` del navegador. Los [avisos entre instancias](../eventos.md#websocket) descartan la lectura anterior. El WebSocket vuelve a autorizar al espectador antes de cada aviso y cada 25 segundos. Si se pierde un aviso, el panel puede conservar la última lectura hasta la siguiente consulta periódica de un minuto. |
| Retención excesiva | Filtro de siete fechas al leer. `apu-maintenance` elimina las filas vencidas en lotes. La auditoría registra `usage.shared` y `usage.erased` sin etiquetas ni minutos. Las copias externas deben expirar según la política del entorno. Antes de reabrir una restauración se deben reconciliar retiradas posteriores y ejecutar la limpieza. |

## Criterio de salida

Las [pruebas de integración](../../backend/internal/httpapi/usage_integration_test.go)
cubren autorización, concurrencia, caducidad, cifrado y retirada.
La [guía de Android](../../android/README.md) describe las pruebas locales.
Se mantiene la restricción de laboratorio hasta revisar batería y permisos en
hardware, base jurídica, distribución y [políticas de Google Play para herramientas de supervisión](https://support.google.com/googleplay/android-developer/answer/12955211).
El prototipo no acredita cumplimiento de las políticas ni habilita bloqueos
remotos, accesibilidad o lectura de mensajes.
