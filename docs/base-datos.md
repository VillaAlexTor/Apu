# Base de datos

## Tecnología y responsabilidades

PostgreSQL es la fuente de verdad para tenants, identidad, suscripciones,
familias, dispositivos, configuración, ubicaciones, auditoría y estados de
comandos. La aplicación es
responsable de migraciones; el ORM no debe crear cambios implícitos en
producción.

## Convenciones

- UUID para entidades públicas.
- `BIGSERIAL` o identidad para tablas de eventos de alto volumen.
- Todas las tablas tienen timestamps UTC cuando aplique.
- Claves foráneas explícitas e índices para filtros por `family_id` y `device_id`.
- `NOT NULL` por defecto; nulabilidad solo con significado de dominio.
- CHECK constraints para estados y rangos simples.
- JSONB solo para payloads versionados, no para relaciones esenciales.

## Integridad y aislamiento

- Toda lectura sensible resuelve primero la familia autorizada.
- Las mutaciones relacionadas usan transacción.
- Los lotes de ubicación tienen restricción única por
  `(device_id, consent_id, batch_id)` y sus puntos por `(device_id, event_id)`.
- El borrado de un dispositivo debe definir explícitamente cascada, revocación o
  retención; nunca depender del comportamiento por defecto.

## Familias y tutores

La migración `00004_families.sql` añade `families` y `family_guardians`. El
tutor es un usuario de `users` con rol `guardian` en `tenant_users`. Dos claves
foráneas compuestas obligan a que la familia y la membresía del tutor compartan
`tenant_id`. La clave primaria evita vínculos duplicados y el índice
`(tenant_id, user_id, family_id)` permite consultar las familias de un tutor.

El nombre y las huellas de la clave opcional de reintento y del nombre original
se conservan durante la vida de la familia. Desvincular elimina la relación.
Suspender la membresía impide el acceso y permite retirar el vínculo antes de
reactivarla. La reversión de la migración elimina ambas tablas y sus datos,
conservando cuentas, membresías y auditoría.

Cada cambio efectivo registra en la misma transacción `family.created`,
`family.renamed`, `family.guardian.assigned` o `family.guardian.unassigned`.
Los eventos identifican actor, organización, familia y, cuando corresponde,
tutor. Se excluyen del listado de auditoría de plataforma. La retención prevista
para auditoría figura en [privacidad](privacidad.md).

## Índices iniciales

- `users(email)` único con `CITEXT`.
- `tenant_users(tenant_id, user_id)`.
- `devices(tenant_id, family_id, status)`.
- `locations(device_id, recorded_at DESC)`.
- `audit_log(tenant_id, family_id, at DESC)`.
- `commands(device_id, status, expires_at)`.

Los índices se validan con `EXPLAIN` sobre volúmenes representativos.

## Cifrado y secretos

Las coordenadas se cifran a nivel de campo con claves fuera de PostgreSQL. Las
claves tienen versión para permitir rotación. El backend nunca registra
plaintext ni claves. La conexión a PostgreSQL usa TLS fuera del entorno local.

## Retención

Un job periódico elimina datos vencidos por tipo, en lotes acotados y con
auditoría operacional. Debe ser idempotente, reanudable y observable.

## Backups

- Backups cifrados y con acceso mínimo.
- Retención de backups documentada separadamente de retención de producto.
- Pruebas periódicas de restauración.
- No restaurar producción sobre entornos de desarrollo sin anonimización.

## Suscripciones

La migración `00005_subscriptions.sql` crea una fila de `subscriptions` por
organización existente. Las altas posteriores se hacen dentro de la transacción
de creación de la organización. El estado comercial se guarda por separado de
`tenants.status`. La versión aumenta en cada cambio, también en las simulaciones.

`simulated_payments` guarda únicamente el evento, organización, actor, versión,
resultado, importe de prueba, moneda y fecha. La clave de evento es global y la
pareja organización/versión es única. El cambio, el evento y la auditoría se
confirman juntos. El retroceso de esta migración elimina el historial comercial
de prueba y conserva las familias y los usuarios.

## Emparejamiento y dispositivos

La migración `00006_pairing.sql` añade `pairing_codes`, `devices` y
`device_nonces`. Las claves compuestas impiden cruzar familias, emisores y
organizaciones. Los códigos usados o invalidados se eliminan. La emisión
también retira los vencidos de la organización. Los identificadores de
solicitud se limpian al volver a usar la instalación o al revocarla.

Una revocación conserva la fila histórica y elimina la clave pública. La
auditoría registra el identificador técnico y el actor, sin el código, alias
o clave. La retención definitiva y el borrado programado de los registros
históricos quedan pendientes antes del uso con datos reales. El retroceso de
esta migración elimina todos los vínculos y códigos de prueba.

## Revocación de acceso

`00007_auth_version.sql` agrega `users.auth_version`. Cada revocación global
incrementa la versión bajo bloqueo de la cuenta. La verificación de identidad
iniciada con una versión anterior ya no puede crear una sesión. El rollback
retira la columna y requiere la versión de la API anterior a este cambio.

## Limpieza de credenciales temporales

`00008_expiry_cleanup.sql` añade índices de vencimiento para las sesiones, los
desafíos de segundo factor y los enlaces de recuperación. Los códigos de
vinculación y los identificadores de solicitudes firmadas ya disponían de
índices equivalentes. La migración solo modifica índices. Revertirla no
recupera filas que se hayan eliminado en una ejecución de mantenimiento.

El comando [apu-maintenance](docker.md#limpieza-de-credenciales-vencidas)
opera sobre las cinco categorías de credenciales, los comprobantes de lotes
y las ubicaciones en una sola transacción. Para las credenciales
omite las filas bloqueadas y deja un margen de una hora tras el vencimiento.
Este margen no prolonga la validez de sesiones ni de códigos. La vista previa
es de solo lectura y puede contar filas ocupadas que una ejecución real omita.
Si falla el registro de auditoría se revierte el lote completo.

## Ubicaciones

`00009_locations.sql` separa las solicitudes y concesiones de ubicación
de la vinculación. Solo puede haber una solicitud o concesión abierta por
dispositivo. Cada evento cifrado pertenece a un dispositivo y a una de sus
concesiones. La [lectura autorizada](api/ubicacion.md) solo accede a la
concesión vigente. El mantenimiento aplica la retención desde la captura
sin la hora de margen de las credenciales.

`00010_location_batches.sql` vincula cada comprobante de recepción al equipo,
el permiso y el identificador del lote. `00011_geofences.sql` cifra los datos
del círculo, añade la autorización específica y enlaza los avisos a las
muestras. Cerrar el permiso elimina las zonas y los avisos de esa autorización.

`00012_location_retention.sql` fija el plazo en la solicitud y elimina la
última inferencia de entrada o salida cuando caduca su muestra. Para una
solicitud pendiente heredada se aplica el plazo mínimo de siete días.
Al reducir un plan se acortan los permisos de la organización en la misma
transacción. Una ampliación posterior no recupera puntos caducados.

## Propuestas de horario

`00014_limit_proposals.sql` añade `devices.limit_revision` y una fila
opcional por vínculo en `limit_proposals`. El código se cifra con un dominio
de autenticación propio. La consulta excluye filas vencidas tras 24 horas
y revalida al emisor. El mantenimiento purga esas filas y el disparador
`clear_unlinked_proposal` elimina la pendiente al revocar el vínculo.
La revisión se conserva tras la retirada para rechazar escrituras antiguas.
Las reglas y los paquetes elegidos se guardan únicamente en Android.

## Intentos compartidos

`00015_attempt_windows.sql` agrega `attempt_windows`. La clave primaria
es un identificador opaco de 32 bytes. Solo se guardan además un entero
positivo y un vencimiento indexado. El reloj de PostgreSQL fija las
ventanas de todas las instancias. La reversión descarta los contadores
en curso y requiere retirar primero todos los procesos que los usan.
Consulta el [procedimiento de despliegue](limites-compartidos.md).

## Conexiones del panel

`00016_websocket_slots.sql` crea `websocket_slots` con seis posiciones
por usuario. Una reserva contiene la referencia al usuario, la posición,
un UUID nuevo y el vencimiento. El reloj de PostgreSQL determina si se
puede renovar o reutilizar. Las filas vencidas se eliminan en lotes de
hasta 1.000 por minuto y por proceso.

La tabla es `UNLOGGED`. Las reservas son temporales y se pueden perder
tras un fallo de PostgreSQL o al cambiar de primario. Una conexión sin
reserva válida se cierra en la siguiente comprobación. Conserva el esquema
y [excluye los datos de la tabla](https://www.postgresql.org/docs/18/app-pgdump.html)
con `pg_dump --exclude-table-data=public.websocket_slots` para las copias
lógicas. Antes de revertir la migración, retira del tráfico las instancias
que usan los [avisos distribuidos](eventos.md#websocket).

## Informes de tiempo de uso

`00013_usage_reports.sql` crea un registro cifrado por vínculo y fecha
de Bolivia. Para leer se comprueban la organización y la familia del vínculo.
El campo `devices.usage_revision` serializa las sustituciones y el borrado.
Un disparador elimina todos los informes al revocar el dispositivo, incluso
si la revocación se origina en el teléfono. La lectura excluye los días
anteriores a los siete vigentes y el mantenimiento elimina los registros
caducados. La reversión a la versión 12 elimina esta tabla, su disparador y
la revisión. Se pierden los informes. Se conservan los dispositivos y los
permisos de ubicación. Consulta el [contrato de datos](api/tiempo-de-uso.md).
