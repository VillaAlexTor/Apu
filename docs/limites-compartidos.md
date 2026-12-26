# Límites de intentos entre servidores

Desde la API 0.13.0, todas las instancias que usan la misma base de escritura
y la misma clave de MFA comparten los contadores de solicitudes. Cambiar de
instancia o reiniciarla conserva los intentos acumulados.

## Puesta en marcha

1. Usa el mismo PostgreSQL de escritura, base de datos y esquema en todas las
   instancias. Configura `APU_ENV` también en `apu-admin` y `apu-maintenance`.
   En staging y producción cada destino TCP, incluidos los de respaldo, exige
   [`sslmode=verify-full`](https://www.postgresql.org/docs/18/libpq-ssl.html).
   El certificado debe cubrir el nombre del servidor. Si la autoridad es
   privada, monta el certificado de confianza en modo de solo lectura y usa
   `sslrootcert`. También se admiten sockets Unix locales. El archivo Compose
   de desarrollo utiliza `local` y está pensado para datos sintéticos.

   Las [migraciones](despliegue.md#migraciones) toman un bloqueo de sesión. Si hay
   un intermediario de conexiones, usa una conexión directa o agrupación por
   sesión durante el arranque.
2. Distribuye la misma `APU_MFA_ENCRYPTION_KEY` mediante el gestor de secretos.
   Comprueba la versión del secreto sin copiar su valor a los registros.
   Una clave distinta separa los contadores y afecta a los secretos TOTP.
   Coordina su rotación con el recifrado de esos secretos y el cambio de
   todas las instancias. Con la nueva clave se inician ventanas nuevas.
3. En `staging` y `production`, configura `APU_ALLOWED_ORIGIN` con el origen
   HTTPS del panel. `APU_PASSWORD_RESET_BASE_URL` debe coincidir con él.
4. Aplica las migraciones, incluida `00015_attempt_windows.sql`, antes de actualizar
   `apu-maintenance`. Las versiones anteriores usan memoria local. Retíralas
   del balanceador antes de considerar globales los límites.
5. Comprueba `/readyz` en cada proceso antes de dirigir tráfico. Verifica la
   conexión, el modo de escritura y los permisos de lectura, inserción,
   actualización y borrado en la tabla. La comprobación no consume intentos.

## IP del cliente

`APU_TRUSTED_PROXY_CIDRS` queda vacía por defecto. La API usa la dirección
del par inmediato e ignora las cabeceras de IP de los clientes.

Si el balanceador reemplaza cualquier valor recibido de `X-Forwarded-For`
por **una sola IP verificada**, se pueden autorizar sus direcciones exactas.
Un ejemplo de documentación es `192.0.2.5/32,2001:db8::5/128`. Usa los
rangos más estrechos posibles y restringe el acceso al puerto de la API.
No incluyas redes que también usen clientes. Consulta las
[consideraciones de seguridad de la cabecera](https://developer.mozilla.org/en-US/docs/Web/HTTP/Reference/Headers/X-Forwarded-For).

Con un par autorizado se rechazan las cadenas de varias IP, las cabeceras
repetidas y los valores inválidos con `400 invalid_client_address`. Si falta
la cabecera se utiliza la IP del par. En ese caso los clientes que pasan por
el mismo proxy comparten los límites por IP.

## Ventanas fijas

| Operación | Contador | Máximo |
| --- | --- | --- |
| Inicio de sesión | IP y cuenta normalizada, por separado | 8 en 15 min |
| Confirmación de contraseña actual | Usuario, común a todas las acciones protegidas | 8 en 15 min |
| Activación y confirmación de recuperación | IP, separado por operación | 8 en 15 min |
| Solicitud de recuperación | IP y cuenta normalizada, por separado | 5 en 15 min |
| Entrada a las tres rutas MFA | IP, compartido | 120 en 5 min |
| Verificación o confirmación de alta MFA | Usuario, incluso con un reto nuevo | 8 en 15 min |
| Emisión de un código y solicitud de ubicación | Usuario, separado por operación | 12 en 5 min |
| Vista previa y confirmación de vínculo | IP, compartido | 12 en 5 min |
| Estado y desvinculación del dispositivo | IP, separado por operación | 120 en 5 min |
| Autorización, retirada y envío de ubicaciones | IP, separado por operación | 120 en 5 min |
| Envío o borrado de informes y revisión desde el teléfono | IP, separado por operación | 120 en 5 min |
| Historial de ubicación, informes, propuestas del panel y apertura de WebSocket | Usuario, un contador para cada grupo | 120 en 5 min |

El primer intento inicia la ventana según el reloj de PostgreSQL. El incremento
es una [operación atómica](https://www.postgresql.org/docs/18/sql-insert.html).
Rechazar una solicitud no extiende el plazo. Una sesión creada libera los
contadores de acceso y, si hubo segundo factor, el de verificación del usuario.
Validar la contraseña actual reinicia su propio contador. Los límites por
código de emparejamiento y por reto MFA siguen vigentes.

- `429 rate_limited` indica que se agotó una ventana. `Retry-After` indica
  una espera conservadora en segundos. La recuperación de contraseña conserva
  la respuesta genérica `202` al alcanzar el límite y no emite otro enlace.
- `503 limits_unavailable` con `Retry-After: 2` indica que no se pudo
  verificar el contador. Se detiene la operación. La API espera hasta un
  segundo por bloqueo y dos segundos por operación de escritura en total.
  No existe un contador local de respaldo.
- Si falla la limpieza de contadores después de confirmar una sesión, la
  sesión sigue siendo válida. La API registra una advertencia sin datos
  personales y los contadores pendientes caducan por sí solos.

## Conservación y capacidad

La tabla almacena una etiqueta HMAC-SHA-256 por ámbito y sujeto, el conteo
y la fecha de vencimiento. La clave se deriva con HKDF-SHA-256 para este uso.
No se guardan IP, correos ni identificadores de usuario en claro en la tabla.
Una fila vencida se reutiliza de inmediato. Cada proceso retira hasta 1.000
filas vencidas por minuto y omite las bloqueadas. Para acumulaciones mayores
se puede usar el [mantenimiento por lotes](docker.md).

Cada proceso admite cuatro cálculos de contraseña simultáneos y 2.048
conexiones WebSocket activas. El máximo de seis conexiones por usuario se
comparte entre instancias desde la [API 0.14.0](eventos.md#websocket).
Mantén los controles de tráfico en el perímetro y reserva una sesión de
PostgreSQL adicional por servidor para los avisos.
