# Privacidad y ciclo de vida de datos

Este documento describe controles técnicos previstos para el SaaS. No sustituye
la [política de privacidad](./politica-privacidad.md), una política legal ni
asesoría jurídica. APU no debe usarse con datos reales de menores hasta completar
la revisión legal y de seguridad.

## 1. Clasificación

| Datos | Sensibilidad | Uso | Retención inicial |
|---|---|---|---|
| Email y cuenta del tutor | alta | autenticación y familia | mientras exista la cuenta |
| Identidad técnica del dispositivo | alta | emparejamiento y sincronización | mientras esté vinculado |
| Coordenadas | muy alta | mapa, historial y geocercas | 7, 30 o 90 días como máximo según el plan |
| Círculos y nombres de zonas | muy alta | detectar entradas y salidas | hasta eliminar la zona o cerrar el permiso |
| Avisos de zona | muy alta | consultar entradas y salidas | caducan con su muestra o con la zona |
| Total diario y hasta cinco nombres visibles opcionales | alta | Informe manual de pruebas | Hoy y los seis días anteriores en Bolivia |
| Estado de batería y conexión | media | Lectura opcional al preparar el informe de hoy | Mismo plazo que su informe |
| Auditoría | alta | seguridad y responsabilidad | 90 días, sujeto a revisión |
| Tokens y secretos | crítica | autenticación/integraciones | nunca en logs; rotación |

Los datos se clasifican y retienen dentro del tenant correspondiente. Los datos
de facturación se mantienen separados de la ubicación y sujetos a obligaciones
legales distintas.

Los mensajes no forman parte del MVP y no deben añadirse a este esquema sin una
decisión específica.

## 2. Recolección y consentimiento

El [ensayo local de tiempo de uso](api/tiempo-de-uso.md) usa autorización por
informe y un permiso independiente en Android. Una vista previa se calcula
al solicitarla. Los [límites por aplicación](api/limites-horarios.md) con
minutos activos también consultan eventos al abrir la lista de reglas o al
activar los avisos o el bloqueo local. La notificación permite detener la sesión. Los descansos
sin presupuesto permiten avisos sin ese permiso. El panel no puede iniciar la
lectura ni conocer las aplicaciones elegidas para los límites. Revocar el
permiso del sistema conserva los informes que ya se compartieron.

En [APU Personal](android-bloqueo-personal.md), mostrar una pausa requiere
acceso de uso incluso durante un descanso general, permiso para mostrarse
sobre otras apps y notificaciones. Durante la sesión, APU consulta las
transiciones de primer plano en el teléfono. Para corregir eventos tardíos
vuelve a consultar hasta seis segundos de actividad reciente. Al arrancar
puede comprobar si Android fechó la salida de APU hasta dos segundos antes
del inicio de la sesión. Mantiene en memoria el paquete elegido que detecta
en primer plano y los totales necesarios para calcular minutos. La lista de selección y
su fecha de instalación se descartan al detenerse. No se recoge el contenido
de las ventanas. Las reglas guardadas sin vínculo se mantienen por separado
en el teléfono al vincularlo. Pueden borrarse desde el modo sin vínculo o
al borrar los datos de la app.

En el [emulador administrado](android-bloqueo-administrado.md), la selección
se confirma para cada sesión y se mantiene en memoria. Para poder deshacer
una suspensión tras una interrupción, la app mantiene en almacenamiento
privado local el paquete y su fecha de instalación hasta confirmar la
liberación. Este archivo se excluye de las copias y de los informes. Si
queda una liberación pendiente al desvincular, el registro local permanece
disponible para reintentarla incluso sin vínculo.

- El onboarding explica qué se recoge, para qué, durante cuánto tiempo y quién
  puede verlo.
- Cada módulo tiene estado visible: `disabled`, `pending_permission`, `active`,
  `error`.
- El permiso de Android se solicita solo después de explicar su finalidad.
- La app muestra un indicador persistente cuando una función de monitoreo está
  activa.
- Desactivar un módulo detiene la recolección futura; no borra automáticamente
  datos históricos salvo que la política del módulo lo indique.

## 3. Acceso y aislamiento

- El usuario solo accede a dispositivos de su familia dentro de su tenant.
- El backend no confía en IDs enviados por el cliente.
- Toda lectura de ubicación queda auditada con actor, dispositivo, rango de
  tiempo y resultado.
- Los tutores asignados y quienes administran la organización cliente
  pueden consultar las ubicaciones compartidas. Soporte y los operadores
  de plataforma quedan excluidos de estas lecturas.
- Las respuestas omiten datos no necesarios para la pantalla solicitante.

## 4. Retención y eliminación

El proceso de retención debe:

1. seleccionar datos vencidos por tipo;
2. eliminar en lotes pequeños para no bloquear el servicio;
3. registrar cantidad y tipo, nunca el contenido;
4. ser idempotente y reanudable;
5. emitir una métrica de éxito o error.

Desvincular un dispositivo revoca credenciales, detiene comandos pendientes,
borra la cola local y programa la eliminación de datos según la política
configurada. La eliminación lógica solo puede usarse si tiene un proceso de
purga posterior verificable.

## 5. Derechos y operaciones futuras

Antes del despliegue público se deben definir procedimientos para acceso,
corrección, exportación y eliminación, junto con responsables y tiempos de
respuesta. También debe definirse la jurisdicción aplicable y el rol legal del
operador del servicio.

## 6. Reglas de implementación

- No incluir datos personales en URLs, nombres de archivos, logs ni mensajes de
  error.
- Cifrar secretos mediante un gestor de secretos.
- Separar claves por entorno y rotarlas.
- No usar datos de producción en desarrollo o tests.
- Usar datos sintéticos en fixtures y capturas.
