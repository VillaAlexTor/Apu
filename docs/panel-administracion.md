# Panel de administración

## Propósito

El panel interno permite operar el SaaS sin convertirse en una vía para leer
datos familiares sensibles.

## Capacidades

- crear, activar, suspender y terminar tenants;
- invitar y desactivar usuarios;
- asignar planes y revisar estados de facturación;
- consultar salud de API, workers, FCM y sincronización;
- ver auditoría operacional;
- gestionar tickets y notas de soporte sin datos sensibles;
- ejecutar acciones excepcionales con doble confirmación.

## Estado implementado

**Planes** permite consultar el consumo agregado, cambiar de plan, pausar o
reanudar el servicio y simular pagos en local o test. Las operaciones se
confirman con la contraseña del operador y quedan registradas. Si hay
simulaciones, se pueden consultar las diez últimas con resultado, moneda,
importe y hora local de La Paz. La auditoría de plataforma excluye los
eventos de familias, dispositivos y emparejamiento.

El panel `/platform`, autorizado en este corte para `platform_admin`, ya permite
consultar el resumen operativo, crear y cambiar el estado de tenants, invitar
usuarios, asignar roles, suspender, reactivar o desactivar cuentas, revocar
sesiones y consultar los últimos registros de auditoría. Las acciones se
autorizan nuevamente en el backend y requieren protección CSRF. Suspender o
desactivar una cuenta revoca sus sesiones activas. La lista de usuarios
permite buscar y retirar invitaciones pendientes antes del vencimiento.
Una invitación retirada libera la plaza aunque el acceso esté pausado.

El acceso de `platform_admin` exige MFA TOTP antes de emitir la sesión. La misma
regla se aplica a propietarios y administradores de tenant; los tutores no
reciben permisos administrativos por completar MFA. La matriz de autorización
se prueba en el backend y `/platform` además rechaza sesiones administrativas
que no hayan verificado el segundo factor.

Facturación, salud de workers, FCM, tickets y acciones excepcionales permanecen
fuera de este corte.

## Restricciones

- No mostrar coordenadas ni historial de ubicación en listados administrativos.
- El operador de `/platform` no recibe informes, propuestas de horario ni sus
  eventos de auditoría. El consumo de un plan se refiere a sus cupos.
- No permitir consultas SQL libres desde la aplicación.
- No permitir impersonación silenciosa.
- El acceso excepcional debe indicar motivo, duración, aprobador y alcance.
- Cada acción administrativa genera auditoría inmutable.
- El soporte debe usar identificadores técnicos y datos sintéticos en pruebas.

## Estados visibles

El panel muestra estado del tenant, plan, pago, usuarios, dispositivos,
última sincronización, errores y retención, pero no contenido sensible.

## Seguridad

MFA obligatorio, sesiones cortas, allowlist de red cuando sea viable, revisión
periódica de roles y alertas ante exportaciones o accesos masivos.

