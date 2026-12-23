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

