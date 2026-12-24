# Eventos y mensajería

## Tipos

APU distingue:

- **Evento de dominio:** hecho persistente, por ejemplo `location.recorded`.
- **Evento de integración:** mensaje entre componentes o proveedor externo.
- **Evento de UI:** actualización no autoritativa para el panel.

## Formato

```json
{
  "id": "evt_01...",
  "type": "location.recorded",
  "version": 1,
  "occurred_at": "2026-11-04T20:00:00Z",
  "family_id": "uuid",
  "device_id": "uuid",
  "data": {}
}
```

El payload de ejemplo es intencionalmente vacío: no se deben incluir coordenadas
ni secretos en logs o canales no autorizados.

## Eventos iniciales

- `device.paired`
- `device.revoked`
- `module.changed`
- `location.recorded`
- `geofence.entered`
- `geofence.exited`
- `command.created`
- `command.acknowledged`

## Reglas

- Todo evento tiene ID único y versión.
- Consumidores deben tolerar duplicados.
- Los eventos no conceden autorización.
- El WebSocket entrega solo eventos de la familia autenticada.
- Los cambios de contrato requieren incrementar versión o compatibilidad.
- Los eventos sensibles se minimizan y se retienen según su política.

## WebSocket

Desde la API 0.14.0, los avisos de ubicación e informes llegan a los paneles
conectados a cualquier réplica. El único mensaje de aplicación que recibe el
navegador es el texto `refresh`. El panel consulta el recurso por HTTP para
obtener su estado vigente. No hay cursor ni historial de mensajes.

### Distribución

1. Una vez confirmado el cambio en PostgreSQL, la instancia avisa a sus
   conexiones locales y publica un aviso en el canal `apu_refresh_v1`.
2. Cada instancia mantiene una sesión de PostgreSQL dedicada a `LISTEN`,
   fuera del grupo de conexiones HTTP. El servidor que publicó el aviso
   ignora su propio eco. Los receptores nunca vuelven a publicar un aviso.
3. La API filtra por dispositivo y módulo. Retirar el vínculo afecta a ambos
   módulos. Cambiar los tutores afecta a la familia. Los cambios de sesión,
   usuario u organización provocan una nueva autorización de las conexiones
   correspondientes sin anunciar a otros usuarios la actividad de la cuenta.
4. Antes de cada envío y cada 25 segundos, el servidor comprueba la credencial
   original, el segundo factor cuando corresponda, el rol, la familia, el plan,
   el vínculo, la autorización del módulo y la reserva de conexión. Si la
   comprobación falla, cierra el canal con `1008`. El cliente vuelve a
   consultar el recurso protegido. Los latidos no cuentan como actividad
   humana en `sessions.last_seen_at`.

Las [notificaciones de PostgreSQL](https://www.postgresql.org/docs/18/sql-notify.html)
son visibles para otros usuarios de esa base. El mensaje interno cifra y
autentica el tipo de aviso, un identificador, el emisor temporal y la hora
con AES-GCM y una clave específica derivada mediante HKDF de
`APU_MFA_ENCRYPTION_KEY`. No contiene coordenadas, informes, paquetes,
correos, cookies ni tokens. Se descartan los mensajes inválidos, los de más
de 60 segundos y los adelantados más de 15 segundos. Cada proceso recuerda
hasta 4.096 mensajes recientes para descartar duplicados y agrupa avisos
pendientes por conexión.

### Capacidad y recuperación

- Ubicación y tiempo de uso comparten **seis conexiones por usuario** en
  toda la instalación y 120 aperturas en cinco minutos. El máximo de 2.048
  conexiones por proceso protege los recursos de cada servidor. Al alcanzar
  un límite se devuelve `429` durante la apertura.
- `00016_websocket_slots.sql` reserva un cupo durante 75 segundos. La API
  lo renueva cada 25 segundos y lo libera al cerrar. Si un proceso desaparece,
  otra réplica puede reutilizar el cupo vencido. Una reserva antigua no puede
  liberar ni renovar la de su sucesor.
- Si falla la escucha o la reserva, las nuevas aperturas reciben `503`.
  El receptor vuelve a conectar con esperas de 1 a 30 segundos. Tras confirmar
  [`LISTEN`](https://www.postgresql.org/docs/18/sql-listen.html), solicita
  una actualización a todos sus espectadores que sigan autorizados.
- La publicación es posterior a la operación de negocio y tiene un plazo
  de un segundo. Si se pierde un aviso, el cambio permanece confirmado.
  El panel vuelve a consultar por HTTP al abrir, reconectar y periódicamente.
  No se garantiza la entrega de cada evento individual.

### Despliegue

Aplica la migración `00016` y despliega todas las réplicas con el mismo
PostgreSQL de escritura, esquema, versión de clave y relojes sincronizados.
Reserva una conexión adicional por proceso. Usa conexión directa o una
agrupación que conserve la sesión. El balanceador debe admitir la actualización
a WebSocket y un tiempo de inactividad superior al intervalo de latido.
Consulta los [requisitos de TLS y proxies](limites-compartidos.md).
La configuración de módulos se mantiene. El ensayo de informes sigue
limitado a `local`, `test` y `ci`.

En una prueba de despliegue, abre el panel por una réplica y genera el cambio
por otra. Comprueba que el panel actualiza los datos por HTTP y que retirar
al tutor termina el canal. No uses datos reales en estas pruebas.

## FCM

FCM es un transporte de comandos, no la fuente de verdad. El backend guarda el
comando, expiración y estado; el dispositivo confirma recepción y ejecución.

