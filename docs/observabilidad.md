# Observabilidad

## Logs

Usar logs estructurados JSON con:

- timestamp UTC;
- nivel;
- servicio y versión;
- `request_id`;
- `trace_id` si existe;
- operación y resultado;
- duración;
- códigos técnicos no sensibles.

Nunca registrar contraseñas, tokens, claves privadas, coordenadas, payloads de
mensajes, códigos de emparejamiento ni headers de autorización.

## Métricas

Métricas iniciales:

- latencia y errores por endpoint;
- intentos de login y emparejamiento;
- lotes aceptados, duplicados y rechazados;
- tamaño y antigüedad de colas Android;
- conexiones WebSocket activas y reconexiones;
- comandos entregados, confirmados, expirados y fallidos;
- ejecución y errores del job de retención.

Las métricas no deben contener emails, IDs sensibles innecesarios ni coordenadas.

## Alertas

Alertar por:

- aumento de `5xx`;
- fallos de migración;
- rate limit anómalo;
- crecimiento sostenido de cola;
- errores de FCM;
- retención atrasada;
- backup fallido;
- intentos de acceso denegado anormales.

## Request ID y correlación

La API devuelve `X-Request-ID` tanto en éxitos como en errores. Si el cliente
envía un único identificador con el formato `^req_[A-Z2-7]{26}$`, se conserva.
En cualquier otro caso la API genera uno nuevo. Nunca se usa como secreto.

El registro HTTP guarda servicio, versión, plantilla de ruta, método, estado,
duración e identificador. Omite la URL completa, parámetros, datos de acceso,
texto de excepciones y contenido de la solicitud.

## Privacidad operacional

Producción debe separar logs de aplicación, auditoría y métricas. El acceso a
logs se limita por rol y se audita. Los datos se retienen el mínimo tiempo
necesario para diagnóstico y seguridad.

Los eventos de auditoría `usage.shared`, `usage.read` y `usage.erased`
corresponden al envío, la lectura y el borrado manual. No incluyas
etiquetas, minutos, porcentaje de batería ni estado de red en los logs.
En la limpieza, `usage_reports` cuenta los informes vencidos del lote.
`limit_proposals` cuenta propuestas caducadas. Los eventos `usage.proposed`,
`usage.proposal_read`, `usage.proposal_reviewed` y `usage.proposal_withdrawn`
no deben incluir el código ni la aplicación elegida. Una consulta del
teléfono solo acredita la solicitud del contenido disponible.
El aviso WebSocket `refresh` solo indica que hay que volver a consultar.

## Receptor de avisos

Cada réplica registra una sesión `apu-realtime` en PostgreSQL. Supervisa
los avisos `realtime listener disconnected` y `realtime listener unavailable`
seguidos de `realtime listener connected` al recuperar la escucha. Las
advertencias `realtime notification not delivered` indican que un cambio
ya confirmado puede tardar hasta la siguiente lectura del panel en aparecer.
No repitas la operación de escritura por esa advertencia.

Una respuesta `503 stream_unavailable` al abrir el WebSocket indica que
falló la escucha o la reserva. `/readyz` comprueba la disponibilidad para
HTTP y puede seguir en verde mientras el panel funciona mediante consultas.
Comprueba la migración `00016`, los permisos de la tabla y el modo de
agrupación por sesión. Verifica también las versiones del secreto y la
sincronización horaria entre instancias. No registres el contenido de los
avisos, los datos de las reservas ni las cabeceras de sesión.

## Privilegios de PostgreSQL

En staging y producción, `/readyz` también comprueba los
[permisos críticos de la API](despliegue.md#migraciones). Si `/healthz`
responde y `/readyz` devuelve `503`, comprobar conexión, modo de escritura
y cambios de privilegios. Una concesión de edición de auditoría sobre una
sola columna también impide recibir tráfico. Investigar el cambio antes de
restablecer los permisos y confirmar la recuperación en el balanceador.
La respuesta pública no incluye el nombre del usuario de base de datos.

