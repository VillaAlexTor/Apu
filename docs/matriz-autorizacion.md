# Matriz de autorización

La autorización se evalúa en el backend. El cliente no puede conceder permisos
por enviar un `tenant_id`, `family_id` o `device_id`.

| Acción | Owner/Admin tenant | Guardian asignado | Dispositivo | Otro tenant | Operador |
|---|---:|---:|---:|---:|---:|
| Listar y consultar familias | Del tenant | Solo asignadas | No | No | No |
| Crear o renombrar familias | Sí | No | No | No | No |
| Listar tutores y asignaciones | Sí | No | No | No | No |
| Vincular o desvincular tutores | Sí | No | No | No | No |
| Generar código | Sí | Sí | No | No | No |
| Confirmar emparejamiento | No | No | Sí, con código | No | No |
| Listar sus dispositivos | Sí | Sí | No | No | No |
| Solicitar o detener ubicación | Sí | Sí | Puede detenerla | No | No |
| Autorizar ubicación o zonas | No | No | Solo el propio con firma | No | No |
| Enviar ubicación | No | No | Sí, activo | No | No |
| Leer historial | Sí, auditado | Sí, auditado | No | No | No |
| Ver informes de tiempo de uso | Sí, auditado | Sí, auditado | No | No | No |
| Crear, reemplazar o retirar una propuesta de horario | Sí, auditado | Sí, auditado | No | No | No |
| Consultar la propuesta vigente | Sí, auditado | Sí, auditado | Solo el propio con firma | No | No |
| Elegir aplicación, guardar límites o activar avisos | No | No | Solo localmente | No | No |
| Compartir un informe | No | No | Solo el propio con firma y revisión vigente | No | No |
| Borrar informes de uso | No | No | Solo los propios con firma y revisión vigente | No | No |
| Crear geocerca | Con permiso específico y cupo | Con permiso específico y cupo | No | No | No |
| Recibir avisos de actualización | Con permiso vigente | Con permiso vigente | No | No | No |
| Enviar comando | Sí, confirmado | Según rol | No | No | No |
| Revocar dispositivo | Sí, con contraseña | No | Solo el propio con firma | No | No |
| Leer coordenadas descifradas | Sí, auditado | Sí, auditado | No | No | No |
| Consultar plan y uso agregado | Sí | No | No | No | Sí |
| Cancelar al final del periodo | Owner | No | No | No | No |
| Cambiar plan o pausar el servicio | No | No | No | No | Sí |
| Simular pagos en local o test | No | No | No | No | Sí |
| Operar infraestructura | No | No | No | No | Sí, sin datos |

## Reglas obligatorias

- Toda ruta con dispositivo debe cargar `tenant_id` y `family_id`.
- Las lecturas de ubicación requieren auditoría.
- El [informe de uso](api/tiempo-de-uso.md) requiere un vínculo activo.
  Su lectura y envío se limitan al laboratorio y a los permisos del plan.
  El teléfono conserva el borrado con el plan pausado. Revocar el vínculo
  elimina los informes en la misma transacción.
- El dispositivo solo escribe datos propios y con credencial vigente.
- Un tutor no puede cambiar la pertenencia de un dispositivo desde una ruta
  ordinaria.
- El operador no tiene una ruta de negocio para leer datos
  sensibles.
- Los WebSocket se filtran por familia y se revalidan tras reconectar.

## Pruebas mínimas

Cada acción debe probarse con actor permitido, actor de otra familia, credencial
revocada, recurso inexistente y payload alterado.
