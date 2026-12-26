# Despliegue y operación

## Entornos

- **Local:** datos sintéticos y servicios Docker.
- **CI:** servicios efímeros, sin secretos de producción.
- **Staging:** configuración similar a producción y datos sintéticos.
- **Producción:** acceso restringido, secretos gestionados y backups activos.

Cada entorno tiene base de datos, claves, credenciales y proveedores de pago
independientes. El repositorio y los artefactos de producción son privados.

## Validación del balanceador

El [ensayo de HAProxy y la comprobación de lectura](balanceador.md) separan
la prueba de fallos en Docker de la verificación del origen autorizado.
Para aceptar producción, registrar la revisión desplegada, la salud de cada
réplica, la evidencia del proveedor y la última restauración probada.

## Pipeline previsto

1. Formato y lint.
2. Tests unitarios.
3. Tests de integración y migraciones.
4. Escaneo de dependencias y secretos.
5. Build reproducible de API, dashboard y APK.
6. Despliegue a staging.
7. Smoke tests.
8. Aprobación explícita para producción.

## Configuración

La configuración se inyecta por variables de entorno o gestor de secretos.
Debe validarse al arrancar; una variable obligatoria ausente impide iniciar el
servicio. No usar secretos por defecto.

## Migraciones

**Cambio operativo para staging y producción.** Ejecutar `apu-migrate` antes
de arrancar las réplicas o usar `apu-admin`. Ambos comprueban las versiones
aplicadas sin alterar el historial. Solo en local, test y CI se conserva la
migración automática. Definir siempre `APU_ENV` de forma explícita.

### Preparación de la base

Usar una base dedicada a APU y el esquema `public`. Separar las credenciales
de cada proceso en el gestor de secretos. Los nombres siguientes corresponden
al [laboratorio](../infra/edge/init-db.sh).

| Proceso | Credencial y alcance |
| --- | --- |
| `apu-migrate` | `apu_owner`, propietario de la base y los objetos de APU, con acceso para instalar `citext` y `pgcrypto` o con ambas extensiones ya instaladas |
| `apu-api` | `apu_app`, cuenta de servicio exclusiva para las réplicas, sin propiedad del esquema, tablas ni secuencias |
| `apu-admin` | Credencial temporal de alta inicial con lectura de `goose_db_version`, lectura e inserción en `users`, incluida `platform_role`, e inserción en `audit_log` |
| `apu-maintenance` | Cuenta separada para las consultas, bloqueos y purgas de [retención](../backend/internal/maintenance/expiry.go), el ajuste del estado de geocercas y el registro de auditoría |

1. Aprovisionar las cuentas mediante el proveedor. Reservar las operaciones
   de administración del clúster para el operador. El usuario de la API
   necesita `LOGIN` y `CONNECT`, sin membresías, superusuario, creación de
   bases o roles, replicación ni permiso para omitir políticas de filas.
   Elegir un nombre de 1 a 63 caracteres con letras minúsculas ASCII, números
   y guion bajo, empezando por letra y sin el prefijo `pg_`.
2. Revisar los [privilegios por defecto de PostgreSQL](https://www.postgresql.org/docs/18/ddl-priv.html).
   En una base dedicada, retirar `TEMPORARY` y `CREATE` de `PUBLIC` para
   la base y `CREATE` de `PUBLIC` para el esquema. Asegurar que el usuario
   de API tampoco los tenga por concesión directa. Limitar la creación en
   [el esquema de búsqueda](https://www.postgresql.org/docs/18/ddl-schemas.html)
   a la cuenta de migraciones. El cliente de APU fija `search_path=public`.
   En instalaciones existentes revisar primero el impacto en otros procesos.
3. Inyectar en el proceso de migración `APU_ENV=staging` o `production`,
   `APU_DATABASE_URL` del propietario con TLS verificado y `APU_RUNTIME_ROLE`
   con el nombre del usuario de la API. Ejecutar `apu-migrate` sin argumentos
   desde la imagen del backend. Usar conexión directa o agrupación por sesión
   para mantener el bloqueo de migraciones.
4. Exigir salida cero. El proceso aplica las migraciones pendientes y después
   concede [permisos explícitos por tabla y columna](../backend/internal/database/deployment.go)
   en una transacción independiente. No crea usuarios, cambia propietarios
   ni retira concesiones antiguas. Si la validación de permisos falla, las
   migraciones ya aplicadas pueden permanecer. Corregir la causa y repetir.
5. Arrancar la API con su propia `APU_DATABASE_URL`. Mantener fuera de las
   réplicas las credenciales del propietario, administrador y mantenimiento.
   Comprobar `/readyz` desde la red privada y [validar el origen](balanceador.md).

### Verificación y cambios de permisos

La API contrasta las migraciones aplicadas con las de la versión instalada.
En cada conexión nueva del grupo y en `/readyz` revisa los permisos críticos,
incluidos los concedidos por columna. Rechaza la edición y borrado de auditoría,
la escritura del rol de plataforma, del historial de migraciones o de pagos
simulados y el acceso de lectura al contenido cifrado de los dos módulos de
uso deshabilitados. Conserva los permisos de borrado que requiere la desvinculación.

Si una réplica pierde la disponibilidad, revisar el historial de versiones,
los permisos efectivos, la conexión de escritura y los certificados. Corregir
el rol y comprobar la recuperación antes de volver a dirigirle tráfico.
Un control de disponibilidad no cierra peticiones en curso ni conexiones
WebSocket existentes. Ante una credencial comprometida, aplicar también el
[procedimiento de incidentes](runbook-incidentes.md).

En una instalación antigua cuya API sea propietaria, conservar la propiedad
para la migración, reemplazar su credencial y crear una cuenta de API nueva.
Ensayar el cambio con datos sintéticos antes de publicarlo. Para volver atrás,
comprobar que las versiones del esquema coincidan con el binario de destino.
Para cambios destructivos usar expansión, migración de datos, cambio de
lectura y escritura y contracción en entregas separadas.

## Backups y recuperación

- Backup cifrado y automatizado.
- Restauración probada periódicamente.
- RPO/RTO se fijarán antes de producción.
- Documentar quién puede restaurar y cómo se rota el acceso.

## Rollback

Un rollback debe poder revertir la aplicación sin destruir datos. Si una
migración no es reversible, el plan debe incluir compatibilidad hacia atrás y
restauración verificada.
