# Modelo de amenazas de APU

**Metodología:** STRIDE  
**Alcance:** MVP de autenticación, emparejamiento, ubicación y panel.

## Activos

- identidad y sesiones de tutores;
- relación familiar y dispositivos vinculados;
- ubicación actual e histórica;
- códigos y claves de emparejamiento;
- configuración de módulos y reglas;
- registros de auditoría;
- credenciales FCM y secretos de infraestructura.

## Límites de confianza

1. Android ↔ Internet ↔ API.
2. Panel ↔ Internet ↔ API.
3. API ↔ PostgreSQL.
4. API ↔ Firebase/FCM.
5. Tutor/menor ↔ interfaces de sus respectivos dispositivos.

## Amenazas y controles

| ID | Categoría | Amenaza | Control requerido | Verificación |
|---|---|---|---|---|
| T-01 | Spoofing | Robo de sesión del tutor | cookie `HttpOnly`/`Secure`, sesión opaca limitada, CSRF, revocación y MFA administrativo | tests de sesión y revocación |
| T-02 | Spoofing | Suplantación de dispositivo | clave en Keystore, firma de solicitudes y nonce/fecha | tests de firma inválida y replay |
| T-03 | Tampering | Alteración de lotes | TLS, validación de esquema, idempotencia y firma | tests de payload y duplicados |
| T-04 | Repudiation | Negación de acceso o comando | auditoría inmutable con actor, acción, objetivo y hora | tests de eventos de auditoría |
| T-05 | Information disclosure | IDOR entre familias | autorización centralizada y consultas con `family_id` | matriz de autorización |
| T-06 | Information disclosure | Filtración por logs | redacción de tokens, coordenadas y secretos | revisión automatizada de logs |
| T-07 | Denial of service | Abuso de API entre servidores | [Límites compartidos](limites-compartidos.md), proxies explícitos, límites de lote y tiempos de espera | Pruebas concurrentes, reinicio, base no disponible y cabeceras ambiguas |
| T-08 | Elevation of privilege | Tutor accede a funciones no habilitadas | permisos por rol, módulo y familia | tests negativos |
| T-09 | Supply chain | Dependencia vulnerable | lockfiles, escaneo CI y actualización controlada | pipeline de seguridad |
| T-10 | Abuse | Uso contra un adulto sin consentimiento | onboarding visible, indicador persistente y prohibición documentada | revisión UX/legal |
| T-11 | Denial of service | Suspensión de una aplicación esencial o de una instalación nueva | lista local explícita, exclusiones del sistema y del perfil, comprobación de la instalación y botón de salida | pruebas de elegibilidad y sustitución en Android |
| T-12 | Denial of service | Una suspensión sobrevive al proceso de APU | registro privado previo, alarma de recuperación y liberación al abrir la app | [pruebas del laboratorio administrado](android-bloqueo-administrado.md) |
| T-13 | Spoofing | Una pausa oculta otra aplicación o se confunde con una pantalla del sistema | marca visible, selección inicial vacía, exclusión de aplicaciones esenciales, salida permanente y navegación de Android | [pruebas de APU Personal](android-bloqueo-personal.md) |
| T-14 | Information disclosure | Se comparten datos del primer plano o se mezclan reglas al vincular el teléfono | selección en memoria, reglas separadas sin copia de seguridad, fin de la sesión al vincular y sin envío automático | pruebas de cambio de vínculo y de permisos |
| T-15 | Information disclosure | Una conexión sobrevive a la retirada de permisos en otra réplica | [Avisos cifrados y revalidación](eventos.md#websocket) antes de cada envío y en cada latido | Cierre remoto por revocación, cambio de credencial y recuperación del receptor |
| T-16 | Denial of service | Exceso de conexiones al repartir aperturas entre servidores | Seis reservas por usuario en PostgreSQL, con vencimiento y renovación por titular | 24 aperturas simultáneas y reutilización sin interferencias de la reserva anterior |

## Requisitos mínimos antes de datos reales

- revisión de seguridad de autenticación y autorización;
- pruebas de replay y de aislamiento entre familias;
- secretos fuera de Git y rotación documentada;
- backups cifrados y prueba de restauración;
- borrado verificable por retención y desvinculación;
- revisión legal específica para la jurisdicción de despliegue;
- mecanismo de reporte responsable en `SECURITY.md`.

## Fuera de alcance inicial

No se aprueba todavía monitoreo de mensajes, bloqueo remoto ni VPN. Cada uno
requiere un análisis STRIDE ampliado y decisión explícita. La accesibilidad sí
es un requisito transversal de las interfaces, aunque sus criterios detallados
se incorporarán progresivamente en cada módulo.
