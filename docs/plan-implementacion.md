# Plan técnico de implementación

Este plan ordena el trabajo para no comenzar por funcionalidades sensibles ni
por pantallas sin contratos definidos.

## Fase 0 — Fundaciones y decisiones

- validar arquitectura, amenazas, privacidad y jurisdicción;
- confirmar licencia y política de contribución;
- crear estructura de monorepo y documentación OpenAPI inicial;
- configurar formato, lint, análisis estático y CI sin secretos;
- definir configuración por entorno y estrategia de migraciones.

**Salida:** repositorio compilable aunque no tenga funcionalidades de negocio.

## Fase 1 — Identidad, tenants y roles

- alta administrativa, login, resolución de rol y revocación de sesión;
- modelo de tenants, usuarios, roles y relación tutor-familia;
- middleware de autenticación;
- auditoría base;
- pruebas de aislamiento.

**Salida:** un usuario autenticado solo puede operar dentro del tenant y las
familias autorizadas.

## Fase 2 — Suscripciones y emparejamiento

El corte local incluye gestión desde `/platform`, cupos de familias, usuarios
y dispositivos, [pagos simulados](suscripciones-facturacion.md) y
[emparejamiento manual en Android](../android/README.md). El proveedor de pago,
los cobros reales y los webhooks se mantienen fuera de esta etapa.

- planes y límites;
- estados de suscripción;
- pagos simulados idempotentes y, en una fase posterior, webhooks del proveedor;
- panel de administración básico;

- código hashado con TTL y rate limit;
- flujo Android visible y consentimiento;
- clave en Keystore;
- registro y revocación del dispositivo;
- contrato y tests de replay.

**Salida:** tenant con acceso comercial verificable y dispositivo vinculado de
manera revocable y auditable.

## Fase 3 — Ubicación y mapa

El [flujo local](api/ubicacion.md) tiene [pruebas reproducibles](evidencia-mvp.md).
La aceptación en staging y la [comprobación en teléfonos físicos](pruebas-ubicacion-android.md)
siguen pendientes.

- permisos y foreground service;
- Room + WorkManager;
- endpoint idempotente de lotes;
- historial paginado;
- WebSocket de eventos;
- retención y geocercas.

**Salida:** MVP funcional con conectividad intermitente.

## Fase 4 — Tiempo de uso y límites

El [prototipo de laboratorio](api/tiempo-de-uso.md) permite enviar un
resumen manual y eliminarlo. Su especificación incluye consentimiento,
amenazas, permisos y pruebas. El acceso especial se limita a depuración.
La habilitación en staging o producción queda pendiente de las
[mediciones de batería y pruebas físicas](pruebas-ubicacion-android.md) y
la revisión de permisos, privacidad y políticas de distribución de Android.
El prototipo incluye [presupuestos por aplicación y descansos](api/limites-horarios.md).
Los avisos requieren activación en el dispositivo. El tutor puede enviar
una propuesta para revisar durante 24 horas. En la variante administrada
del laboratorio se puede [suspender aplicaciones](android-bloqueo-administrado.md)
tras elegirlas y confirmar la sesión en el emulador. Esa decisión se conserva
solo en memoria y se puede revocar en cualquier momento.
En [APU Personal](android-bloqueo-personal.md) se puede cubrir una aplicación
elegida al agotar su presupuesto o durante un descanso, incluso sin vínculo.
Quedan pendientes la [matriz física de pruebas](../android/lab/personal/registro.csv)
y la medición del consumo con una sesión activa.

## Fase 5 — Capacidades de alta sensibilidad

Mensajes, accesibilidad, VPN y bloqueo remoto requieren aprobación explícita,
revisión legal y de seguridad. No se implementan como atajos del MVP.

## Definition of Ready

Una tarea puede entrar a desarrollo solo si tiene:

- objetivo y actor definidos;
- contrato o interfaz;
- estados y errores;
- autorización y auditoría;
- impacto de datos y retención;
- casos de prueba;
- criterio de aceptación observable.

## Definition of Done

Una tarea está terminada cuando:

- compila y pasa formato, lint y tests;
- incluye migración y rollback si corresponde;
- actualiza OpenAPI y documentación;
- no introduce secretos ni datos reales;
- tiene logs seguros y errores explícitos;
- se verificó en el flujo afectado.
