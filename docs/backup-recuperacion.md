# Backups y recuperación

## Objetivos

Los valores definitivos de RPO/RTO se fijarán por plan. Propuesta inicial:

| Servicio | RPO objetivo | RTO objetivo |
|---|---:|---:|
| Configuración y cuentas | 1 hora | 4 horas |
| Ubicaciones | 24 horas | 8 horas |
| Auditoría y facturación | 1 hora | 4 horas |

## Estrategia

- backups automáticos cifrados;
- copia separada del entorno principal;
- retención por política y obligación legal;
- claves de backup separadas y acceso mínimo;
- snapshots y backups lógicos según tamaño;
- verificación de integridad.

## Restauración

1. Declarar incidente y responsable.
2. Aislar el entorno afectado.
3. Seleccionar punto de recuperación.
4. Restaurar en entorno controlado.
5. Verificar migraciones, aislamiento por tenant y consistencia.
6. Reanudar servicios gradualmente.
7. Documentar pérdida, tiempos y acciones correctivas.

## Pruebas

El comando `pnpm test:compose` desde `dashboard/` ejecuta un ensayo tras el
recorrido completo de navegador. [El script](../backend/scripts/verify-restore.sh)
solo acepta la base sintética `apu_e2e`. Transfiere una copia lógica por
tubería a una base temporal del mismo contenedor PostgreSQL 18. Contrasta la
versión del esquema, los conteos, la suscripción cancelada, el pago y la
auditoría. Compara también las huellas del historial cifrado y de los
comprobantes. Verifica el contenido cifrado de un informe de uso, la
revisión del vínculo, la eliminación al desvincular y los registros de
lectura y borrado. Distingue un dispositivo vinculado con la ubicación detenida
de otro desvinculado. Verifica que un dispositivo revocado siga sin clave y que las
restricciones impidan mezclar familias entre organizaciones. Al terminar
elimina la copia. Este ensayo también se ejecuta en CI.

Después de la restauración, `pnpm test:compose` envejece solo los registros
del entorno sintético. El perfil `retention` elimina las 35 muestras y los
dos comprobantes y el informe de uso. Registra las cantidades. La comparación de bytes no
sustituye una prueba de descifrado con las claves originales. Mantén las
claves de MFA y de ubicación separadas de la copia de la base de datos.

La prueba no mide el RPO o RTO de producción ni cubre el cifrado de copias
externas o la recuperación de las claves de producción.

Probar restauración al menos trimestralmente y después de cambios importantes.
Usar datos protegidos: nunca copiar una restauración de producción a desarrollo
sin controles de acceso y anonimización.

## Eliminación y solicitudes

Los backups pueden conservar datos hasta el fin de su ciclo técnico. La política
de eliminación debe documentar cómo se atienden solicitudes mientras existen
copias y qué excepciones legales aplican.

Antes de volver a servir los informes de uso desde una copia, reconcilia
los borrados y las desvinculaciones posteriores a la copia. Comprueba
las revisiones de cada instalación y ejecuta la [purga por antigüedad](docker.md).
Si no se pueden reconstruir esas retiradas, mantén la lectura deshabilitada.
Para `limit_proposals` reconcilia también las retiradas y sustituciones con
`devices.limit_revision`. Si faltan datos para validarlas, descarta las
propuestas de la copia antes de reabrir la API y avanza las revisiones.
La restauración no recupera las reglas locales del teléfono.

