# Evidencia de las pruebas del MVP

La verificación se realizó en un entorno local con PostgreSQL 17 y 18, cuentas y
familias sintéticas, Edge y emuladores de Android 8, 9, 11 y 15. Esta matriz
distingue las comprobaciones locales de la aceptación en staging exigida
por los [criterios del MVP](criterios-aceptacion.md).

## Contraste en APU Personal 0.6.1

El 24 de diciembre de 2026 se repitió el recorrido de [APU Personal](android-bloqueo-personal.md)
con Lectura de prueba en Android 15. La actividad de Lectura mantiene el
foco durante la pausa. Ahora adapta el fondo y los iconos de sus barras al
tema del sistema. La pausa refuerza el contorno de **Detener y liberar**.
En horizontal muestra las dos salidas junto al motivo.

| Prueba en el emulador de Android 15 | Resultado |
|---|---|
| Pausa oscura con letra al 130 %, 480 × 800 | En la imagen de 0.6.0, cada botón de navegación daba 1,50 a 1. En 0.6.1 los tres dieron 9,34 a 1 tanto por descanso como por minutos agotados. |
| Pausa oscura con letra al 130 %, 800 × 480 | Las tres teclas laterales dieron 9,34 a 1. Se verificó la visibilidad de las dos salidas antes de desplazar el contenido y se pulsaron ambas. |
| Pausa clara con letra al 100 %, 480 × 800 | Cada botón de navegación dio 8,61 a 1. |
| Navegación por gestos | Indicador visible en tema oscuro. Se probó el recorrido de selección y las dos salidas de APU con gestos activados. El medidor de tres teclas no se aplica a este modo. |
| Regresión | Pasaron los diez escenarios de la variante personal con tema oscuro y letra al 130 %, incluida la prueba de un minuto real. Se verificó el restablecimiento de los dos accesos especiales. |

El [procedimiento](android-bloqueo-personal.md#contraste-de-la-pausa)
empleó los PNG originales y una barra de 60 píxeles. Hubo demoras en el
primer arranque del emulador. Se repitieron las ejecuciones interrumpidas
y se descartaron las imágenes en las que un aviso del lanzador oscurecía
la aplicación. Estos resultados corresponden a Lectura de prueba. Otras
aplicaciones pueden configurar la barra de forma distinta.

En Android 9 pasaron los nueve escenarios aplicables en modo oscuro con
letra al 130 %. Tras un tiempo de espera agotado al cambiar de actividad,
el guion espera al inicio de Android entre pruebas en esa versión. Se
repitió la selección con letra al 200 % en un ancho de 349 dp y con la
pantalla girada. En vertical hay que desplazar el contenido para llegar a
**Detener y liberar**. En horizontal se ven los dos botones y se puede
desplazar por separado el motivo. La imagen del emulador no dibujaba
teclas de navegación en pantalla, así que se excluyó de la medición.

Se aprobaron 62 pruebas JVM, entre ellas las cuatro de
[contraste de la paleta y recursos de Lectura](../android/app/src/test/java/app/apu/familia/ui/ThemeContrastTest.kt).
Las cuatro variantes y Lectura de prueba compilaron y pasaron Lint sin
errores, con advertencias. Las huellas de los APK de APU Personal y Lectura
del kit coincidieron con las instaladas en ambos emuladores.
El diagnóstico USB pasó 35 casos con ADB simulado y las comprobaciones
de activación explícita del diagnóstico de pantalla. El equipo de
desarrollo devolvió `NoDevice`. Quedan pendientes las
[25 pruebas físicas](../android/lab/personal/registro.csv).

## Pausas en APU Personal 0.6.0

Las [pruebas de la variante personal](android-bloqueo-personal.md) se
ejecutaron con Lectura de prueba, una aplicación sin permisos, y sin
administración del dispositivo. Se comprobó la pantalla de pausa sobre
una aplicación real del emulador. La prueba por minutos usa el reloj y los
eventos de uso de Android.

| Entorno | Resultado |
|---|---|
| Lógica Android | 58 pruebas JVM aprobadas. Las [diez nuevas](../android/app/src/test/java/app/apu/familia/limits/PersonalLimitsTest.kt) cubren la selección, los eventos tardíos, el recuento sin duplicados, los permisos, el reloj y los motivos simultáneos. |
| Android 15, API 35 | Diez escenarios aprobados. Incluyen denegación de uso, pantalla y notificaciones, selección y cancelación, modo sin vínculo, pausa por minutos, fin del descanso, pantalla apagada y Ajustes, desvinculación y pérdida del acceso de uso. |
| Android 9, API 28 | Pasaron los nueve escenarios aplicables. Se repitió el recorrido completo con la selección integrada en la actividad y el manejo de eventos tardíos. La solicitud del permiso de notificaciones solo se prueba desde Android 13. |
| Compatibilidad con `debug`, API 35 | Ocho pruebas aprobadas. Cinco de instalación, vinculación y almacenamiento, dos de reglas y avisos, una del umbral de uso con reloj real. |
| Control visual | Capturas de teléfono en Android 9 y Android 15, incluidas cuatro en tema oscuro con letra al 130 %. Las dos acciones de salida se mantienen accesibles. Se observó bajo contraste en los botones de navegación de Android durante la pausa oscura sobre Lectura de prueba. |
| APK | Las cuatro variantes compilaron y pasaron Android Lint sin errores. Solo `personal` solicita `SYSTEM_ALERT_WINDOW`. Solo `managed` declara el receptor de administración. La aplicación de lectura carece de permisos. |
| Protección del laboratorio | 27 escenarios de los guiones de emulador y 28 comprobaciones con ADB simulado. El diagnóstico USB reconoce los dos APK y los permisos de la variante personal. |

El diagnóstico del equipo de desarrollo devolvió `NoDevice`. Quedaron
pendientes las 21 comprobaciones físicas de esa versión, incluidas las
restricciones del fabricante, la latencia y el consumo de batería.

## Bloqueo local de aplicaciones administradas

El 23 de diciembre de 2026, APU Familia 0.5.0 incorporó el
[bloqueo local administrado](android-bloqueo-administrado.md) en un APK
exclusivo para el laboratorio. Las pruebas utilizaron un vínculo sintético
y una aplicación de lectura sin permisos. El guion comprobó las huellas de
los tres APK instalados antes de asignar la administración temporal.

| Comprobación | Evidencia local |
|---|---|
| Lógica de Android | 48 pruebas JVM aprobadas. Las 13 de [bloqueo y recuperación](../android/app/src/test/java/app/apu/familia/limits/BlockScheduleTest.kt) cubren la medianoche de Bolivia, los motivos simultáneos, el cambio de instalación, las sesiones interrumpidas y los fallos al liberar. |
| Separación de variantes | Compilación y Lint sin errores en `debug`, `managed` y `release`. Las dos primeras tienen firma de depuración v2. Solo `managed` incluye el administrador. Se verificaron los permisos de los APK y 18 escenarios de rechazo y validación con ADB simulado. |
| Android 11, API 30 | Pasaron los [seis casos instrumentados](../android/app/src/androidTest/java/app/apu/familia/limits/ManagedLimitsTest.kt). Se rechazó el bloqueo sin propietario, se respetó una suspensión previa, se recuperó el registro privado y se liberó al desvincular. Se comprobó la selección con cancelación y parada sin permiso de uso. |
| Android 15, API 35 | Los mismos seis casos pasaron con el permiso de notificaciones concedido al APK de prueba. En el primer intento Android cerró el proceso por demora al iniciar. Se repitió la suite con los mismos APK tras desactivar el Bluetooth virtual que fallaba en la imagen del emulador. |
| Acceso de uso revocado en Android 15 | En un séptimo caso se retiró el permiso mientras el selector estaba abierto. Al confirmar apareció la explicación y la acción para revisar Ajustes. La sesión permaneció inactiva y el paquete disponible. Se verificó la retirada final del administrador temporal. |
| Reloj y uso reales del emulador | Al terminar el descanso el paquete volvió a estar disponible y la sesión siguió activa. Tras consumir un minuto adicional en primer plano, Android suspendió la aplicación. La acción de la notificación la liberó. El guion retiró la administración al cerrar. |
| Interfaz | En Android 11 y 15 se repitió la selección en tema claro y en oscuro al 130 %, desde un formulario sin aplicaciones preseleccionadas. |
| Variante ordinaria en Android 15 | Ocho pruebas instrumentadas aprobadas. Cinco de vinculación, interfaz y almacenamiento, dos de límites con y sin permiso y una de aviso al consumir el minuto siguiente de uso real. El diagnóstico USB pasó 19 escenarios simulados. |

Los resultados se limitan al laboratorio. Faltan mediciones físicas, pruebas
de perfil de trabajo independiente y revisión de distribución. La aplicación
ordinaria para teléfonos conserva los avisos locales. El panel sigue enviando
propuestas que se revisan en el equipo.

## Horarios por días de la semana

El 23 de diciembre de 2026, APU Familia 0.4.1 amplió la selección a varias
reglas por aplicación. Se ejecutaron 35 pruebas JVM, incluidas 15 de reglas,
avisos, recuento y códigos. La variante de depuración pasó la comprobación
de firma v2. Se inspeccionaron ambos manifiestos compilados. Android Lint
registró cero errores, 15 avisos en depuración y 17 en distribución. Incluyen
versiones de dependencias, uso de extensiones KTX y la declaración de
visibilidad de aplicaciones que se omite a propósito en distribución.

En Android 11 se guardaron límites distintos de lunes a viernes y para el
fin de semana. Se importó una propuesta con días ya reservados y se comprobó
que no se podía guardar hasta corregirlos. Al borrar el segundo horario
se conservó el primero. La prueba con acceso de uso denegado también pasó.
Después se aclaró el texto de los días sin presupuesto activo para mostrar
el límite de esa regla sin contradecir los demás horarios.

El [ensayo de umbral](../android/app/src/androidTest/java/app/apu/familia/limits/LimitThresholdTest.kt)
se ejecutó en la imagen estándar de Android 11 durante la transición desde
0.4.0. Se sumó un minuto al valor inicial de Ajustes, se abrió esa aplicación
y se esperó el aviso de APU. Se verificaron el límite alcanzado con una
segunda lectura del sistema, la visibilidad privada y la acción de parada
desde la notificación. No se adelantó el reloj ni se inyectaron eventos.

En el panel, una copia sin `.next` ni `next-env.d.ts` reprodujo la falta del
tipo `LayoutProps` del primer intento de integración continua. Se comprobó
en esa copia que `pnpm exec next typegen` seguido de `pnpm exec tsc --noEmit`
resuelve la comprobación de tipos.

## Límites y horarios en laboratorio

El 23 de diciembre de 2026 se probó la API 0.12.0 con PostgreSQL 17 y las
migraciones hasta `00014`, el panel web y APU Familia 0.4.0 de depuración.
Los resultados corresponden a cuentas y aplicaciones sintéticas.

| Comprobación | Resultado |
|---|---|
| API | 129 casos y subcasos de Go con `-race`. Pasaron las comprobaciones de firma, caducidad, baja y reasignación del tutor, auditoría, rechazo de revisiones antiguas y escrituras simultáneas. `go vet`, Staticcheck, gosec y govulncheck sin hallazgos. |
| Panel | TypeScript, ESLint, auditoría y compilación de producción correctos. Dos pruebas de Playwright en Edge con Compose. Se validaron la propuesta semanal, los errores de entrada, el envío, la sustitución y la retirada a 360 y 1280 píxeles. También pasaron la restauración y la purga con datos sintéticos. |
| Android | 32 pruebas JVM aprobadas, incluidas 12 de [reglas y contadores](../android/app/src/test/java/app/apu/familia/limits/LimitTest.kt). [Verificación de ambos manifiestos](../android/scripts/verify-apks.sh) y de la firma v2 del APK de depuración. |
| Android 11, API 30 | [Gestión de reglas y avisos](../android/app/src/androidTest/java/app/apu/familia/limits/LimitsTest.kt) con permiso concedido y denegado. El [recorrido con PostgreSQL](../android/app/src/androidTest/java/app/apu/familia/usage/UsageWorkflowTest.kt) probó la consulta firmada sin propuesta y con propuesta, la revisión sin guardado automático y el envío separado de informes. |
| Paquete de pruebas | 19 situaciones simuladas de ADB y 9 de protección del emulador. Verificación de integridad y contenido del ZIP con 23 casos pendientes. Sin dispositivo físico conectado al repetir el diagnóstico en Windows. |

Durante la prueba de edición, el reloj de Compose intentó medir la vista
desde un hilo de entrada y salida mientras Android la dibujaba. Se pasó a
`StandardTestDispatcher` en la instrumentación de límites y de informes
para que las reanudaciones se planifiquen en el hilo de interfaz.
Las [pruebas físicas](pruebas-ubicacion-android.md) siguen pendientes.

## Verificación anterior de informes de uso

El 23 de diciembre de 2026 se comprobó la API 0.11.0 con las migraciones
hasta `00013` y la app Android 0.3.0. Los resultados describen el código de
esa sesión. Para evaluar cambios posteriores hay que ejecutar de nuevo las
pruebas correspondientes.

| Comprobación | Resultado observado |
|---|---|
| Go 1.26.12 con PostgreSQL real de pruebas | 127 casos y subcasos aprobados con `go test -race -count=1 -json ./...`. La prueba que requiere el emulador se omitió en esa orden y se ejecutó aparte. |
| Análisis de Go | `go vet`, Staticcheck, gosec y govulncheck sin hallazgos. |
| Dashboard | ESLint, TypeScript, compilación de producción y `pnpm audit` aprobados. |
| Navegador y recuperación | Playwright en Edge contra las imágenes de Compose, incluida la recuperación de contraseña local. La comprobación de restauración pasó en una base desechable. |
| Contratos y repositorio | OpenAPI y actionlint aprobados. Gitleaks sin hallazgos en el contenido del árbol de trabajo revisado. |
| Android | Veinte pruebas JVM aprobadas. Android Lint sin errores en ambas variantes y con quince avisos en cada una. En depuración corresponden a doce avisos de dependencias y tres recomendaciones de Kotlin. |
| APK 0.3.0 | [Comprobación de los manifiestos finales](../android/scripts/verify-apks.sh) aprobada. Firma v2 válida en depuración. El permiso de tiempo de uso está ausente en la compilación de distribución sin firma. |

### Resultados por versión de Android

| Emulador | Permisos y acceso de uso | Instalación, interfaz y almacenamiento | Recorridos con PostgreSQL |
|---|---|---|---|
| Android 8, API 26 | 4 de 4. Se explica el requisito de Android 9 sin ofrecer ajustes de uso | 5 de 5 | No se ensayaron |
| Android 9, API 28 | 5 de 5 | 5 de 5 | Uso y ubicación aprobados |
| Android 11, API 30 | 5 de 5. Se comprueba además el descarte al pausar y volver a la aplicación | 5 de 5 | Uso y ubicación aprobados |
| Android 15, API 35 | 6 de 6, incluida la denegación de notificaciones | 5 de 5 | Uso y ubicación aprobados |

En total pasaron 46 ejecuciones instrumentadas en los cuatro emuladores.
Son repeticiones de los mismos escenarios en distintos sistemas. El
recorrido de uso y el de ubicación cuentan como una ejecución cada uno
por sistema probado. En ambos se comprobó también el éxito del servidor Go.

En Android 8 la comprobación inmediata del título de vinculación falló
dos veces mientras se cerraba el teclado. Se verificó la transición en
pantalla y se ajustó la prueba para esperar a que el título fuera visible
antes de abrir la confirmación de desvinculación.

Los emuladores funcionaron sin aceleración de hardware. En Android 15 el
sistema reinició servicios y cerró un primer intento por falta de respuesta.
Se desactivaron la telefonía y Bluetooth del emulador, se conectó su Wi-Fi
virtual y se precompilaron los paquetes de prueba. Pasaron los seis casos
de permisos, las cinco pruebas de instalación, interfaz y almacenamiento,
el recorrido de tiempo de uso con la API y el de ubicación con pérdida
de respuesta. Se repitió este último tras adaptar la sincronización
por USB a redes sin Internet validado en la compilación local.
La validación funcional no mide el rendimiento ni el consumo de batería
en un teléfono físico.

## Identidad, familias y acceso comercial

| Qué se comprueba | Evidencia reproducible | Alcance |
|---|---|---|
| MFA, códigos de recuperación, sesiones, cambios de contraseña y permisos | [Pruebas de acceso](../backend/internal/httpapi/security_integration_test.go) y [HTTP](../backend/internal/httpapi/server_test.go) | Se rechazan credenciales antiguas. La [renovación](../backend/internal/httpapi/renewal_integration_test.go) conserva MFA, rota los secretos, impide renovar sesiones revocadas y revierte ante fallos de auditoría. |
| Aislamiento por organización y asignación | [Familias](../backend/internal/httpapi/family_integration_test.go) | Incluye escrituras entre organizaciones, retirada de acceso, duplicados y reversión ante errores de auditoría. |
| Reserva, caducidad, retirada y activación simultánea de invitaciones | [Invitaciones](../backend/internal/httpapi/invitation_integration_test.go) | Solo se admite una transición final por enlace. |
| Límites, reducción de plan, gracia y revocación durante la pausa | [Suscripciones](../backend/internal/httpapi/subscription_integration_test.go) y [dispositivos](../backend/internal/httpapi/device_integration_test.go) | Se compite por la última plaza y se comprueba el aislamiento del historial de pruebas. |
| Simulación, cancelación y permisos desde el navegador | [Recorrido Playwright](../dashboard/e2e/subscriptions.spec.ts) | Operador, propietario y tutor. Incluye rechazo de contraseña y retirada de permisos. Sin proveedor de cobro. |
| Reintento simultáneo y pagos competidores | [Pruebas de concurrencia](../backend/internal/httpapi/payment_concurrency_integration_test.go) | Ocho reintentos del mismo evento producen una sola renovación. Entre ocho eventos distintos con la misma versión se acepta uno. |
| Migración desde el esquema anterior | [Migración y rollback](../backend/internal/httpapi/migration_integration_test.go) | Conserva las familias incluso cuando se supera el plan de mayor capacidad. |

## Instalación Android

| Qué se comprueba | Evidencia reproducible |
|---|---|
| Formato, vencimiento, intentos, código de un solo uso y firma | [Validación](../backend/internal/device/device_test.go) e [integración HTTP](../backend/internal/httpapi/device_integration_test.go) |
| Rechazo de una solicitud repetida y revocación desde el panel | [Cliente de pruebas](../dashboard/e2e/installation.ts) y [pruebas con PostgreSQL](../backend/internal/httpapi/device_integration_test.go) |
| Confirmación explícita, doble pulsación y recuperación después de un corte | [Pruebas JVM](../android/app/src/test/java/app/apu/familia/pairing/) |
| Clave local no exportable, reapertura, firma y borrado | [Prueba de Keystore](../android/app/src/androidTest/java/app/apu/familia/data/PhoneInstallationTest.kt) |
| Código manual, aceptación, cancelación y desvinculación | [Prueba de Compose](../android/app/src/androidTest/java/app/apu/familia/ui/PairingScreenTest.kt) y [recorrido contra la API](../android/README.md#probar-con-el-servidor-local) |

En el emulador, la vinculación con el servidor local creó una sola instalación,
la reapertura recuperó su estado y la desvinculación liberó la plaza. Queda
pendiente repetirlo en un teléfono físico. Las pruebas instrumentadas usan
datos sintéticos y se ejecutan aparte del trabajo de compilación de CI.

## Ubicación, mapa y geocercas

| Qué se comprueba | Evidencia reproducible |
|---|---|
| Límites del lote, fechas, duplicados y aislamiento del cifrado | [Muestras](../backend/internal/location/batch_test.go) y [zonas](../backend/internal/location/fence_test.go) |
| Permisos, lotes firmados, paginación, filtro diario, WebSocket y retirada de acceso | [Integración HTTP con PostgreSQL](../backend/internal/httpapi/location_integration_test.go) |
| Permiso separado, notificación, almacenamiento, envío y retirada con respuesta perdida | [Prueba Android](../android/app/src/androidTest/java/app/apu/familia/location/EmulatorRoundTripTest.kt) y [servidor de pruebas](../backend/internal/httpapi/android_integration_test.go) |
| Mapa, marcador centrado, historial, zonas y avisos | [Navegador con datos sintéticos](../dashboard/e2e/subscriptions.spec.ts) |
| Restauración de 35 muestras y dos comprobantes y eliminación tras simular caducidad | [Flujo de Compose](../dashboard/e2e/compose.mjs) |
| Actualización desde la versión 9 con un permiso pendiente y otro cerrado, retroceso a la 8 y reaplicación | [Migraciones](../backend/internal/database/location_migrations_test.go) |

En el recorrido integrado los permisos de Android se concedieron por ADB.
Se introdujo una posición sintética en el servicio de la aplicación.
Se comprobó el cierre desde la acción de la notificación. Los diálogos del
sistema y la recepción real del GPS requieren pruebas manuales adicionales.
La variante `assembleRelease` compiló sin firma. El APK de depuración está
limitado al entorno de pruebas. Consulta la [lista de validación física](pruebas-ubicacion-android.md).

## Tiempo de uso en laboratorio

| Qué se comprueba | Evidencia reproducible |
|---|---|
| Día de Bolivia, apagado y reinicio, intervalos incompletos, uso simultáneo, filtros de etiquetas y meta diaria | [Pruebas JVM](../android/app/src/test/java/app/apu/familia/usage/ScreenSummaryTest.kt) |
| Permisos de ubicación, aproximación y notificaciones | [Matriz de permisos](../android/app/src/androidTest/java/app/apu/familia/location/PermissionMatrixTest.kt) |
| Acceso de uso concedido o denegado, vista privada, descarte, lectura opcional de batería y red | [Prueba de interfaz](../android/app/src/androidTest/java/app/apu/familia/usage/UsageAccessTest.kt) |
| Meta local, vista previa sin transmisión, envío explícito, cancelación del borrado y retirada real | [Recorrido de Android y PostgreSQL](../android/app/src/androidTest/java/app/apu/familia/usage/UsageWorkflowTest.kt) |
| Firma, cifrado, acceso de tutores, repetición, concurrencia, auditoría, borrado y caducidad | [Pruebas HTTP](../backend/internal/httpapi/usage_integration_test.go) y [esquema](../backend/internal/device/usage_test.go) |
| Totales con cobertura parcial, cambios en directo, pérdida de conexión, borrado durante el corte y selección entre dos equipos | [Playwright en Edge](../dashboard/e2e/subscriptions.spec.ts) a 360 y 1280 píxeles |
| Restauración de informes cifrados, borrado por retención y reversión a la versión 12 | [Restauración](../backend/scripts/verify-restore.sh) y [migraciones](../backend/internal/database/location_migrations_test.go) |
| Equipo ausente, sin autorizar, emulado, ambiguo, perfil activo y comparación del APK | [19 escenarios simulados de diagnóstico USB](../android/scripts/tests/PhonePreflight.Tests.ps1). ADB en Windows indicó `NoDevice`. |
| Exclusión de teléfonos y resultados incompletos del guion de emulación | [9 escenarios simulados](../android/scripts/tests/EmulatorGuard.Tests.sh) |
| Contenido del ZIP y comprobación del APK | [Prueba del paquete](../android/scripts/tests/PhoneKit.Tests.ps1). La hoja de laboratorio se entrega con resultados en blanco y estado pendiente. |

Consulta el [contrato y análisis de amenazas](api/tiempo-de-uso.md). El
ensayo no acredita consumo real, compatibilidad con las restricciones de
cada fabricante ni aceptación para su distribución.

## Operación

| Qué se comprueba | Evidencia reproducible |
|---|---|
| Configuración de los entornos | [Pruebas de arranque](../backend/cmd/apu-api/main_test.go) |
| Correlación de solicitudes y omisión de datos sensibles en errores | [Pruebas de registro](../backend/internal/httpapi/observability_test.go) |
| Retirada por lotes de credenciales vencidas | [Pruebas de mantenimiento](../backend/internal/httpapi/maintenance_integration_test.go) |
| Restauración, enlaces revocados e integridad entre organizaciones | [Verificación de restauración](../backend/scripts/verify-restore.sh) desde [Compose temporal](../dashboard/e2e/compose.mjs) |
| Compilación y controles automáticos | [Definición del flujo de GitHub Actions](../.github/workflows/quality.yml) y [guía de ejecución local](guia-desarrollo.md) |

La definición del flujo no acredita por sí misma una ejecución remota.
Las pruebas locales de restauración usan una base separada y no demuestran
la existencia de copias externas ni un tiempo de recuperación en producción.

## Límites de intentos compartidos

El 24 de diciembre de 2026 se probó la API 0.13.0 con datos sintéticos y la
migración `00015` en PostgreSQL 17 y 18. En la versión 18 se ejecutaron
también las pruebas de Go con detección de carreras.

- Tres arranques concurrentes aplicaron una sola vez la migración.
  De 48 operaciones concurrentes sobre un mismo contador desde dos grupos
  de conexiones, se admitieron exactamente ocho. Un intento rechazado
  mantuvo el vencimiento original.
- En dos procesos locales de la API se alternaron 12 solicitudes vacías
  de vista previa de emparejamiento. Los dos devolvieron `429` al agotar
  el límite. Reiniciar uno conservó el contador y otra IP pudo continuar.
- Las pruebas cubrieron la renovación del reto MFA, recuperación con
  respuesta uniforme, indisponibilidad del almacén, conexión de solo lectura,
  limpieza de 1.001 filas vencidas y conservación de las filas activas.
- Con PostgreSQL 18 y un certificado temporal se comprobaron la migración,
  `/readyz` y la vista previa de mantenimiento por TLS. Se rechazó una
  conexión cuyo nombre de destino no figuraba en el certificado.

El laboratorio usó contenedores locales. Queda pendiente validar la red,
los certificados y los proxies del despliegue real. Consulta la
[guía operativa](limites-compartidos.md).

## Avisos entre servidores

El 24 de diciembre de 2026 se probó la API 0.14.0 y la migración `00016`
en PostgreSQL 17 y 18. Las [pruebas de integración](../backend/internal/httpapi/realtime_integration_test.go)
usan bases sintéticas y conexiones independientes.

- Dos instancias compartieron el cupo de seis reservas ante 24 solicitudes
  concurrentes. Con seis WebSockets abiertos entre ubicación e informes,
  ambas rechazaron el siguiente. Cerrar sesión terminó los seis canales.
- Se comprobó la reconexión tras interrumpir el receptor de PostgreSQL,
  la entrega tras reconectar y la retirada de acceso. También se probó
  el cambio de credencial de una sesión y el cierre ordenado del servidor.
- En un ensayo adicional con dos procesos de la API en Docker, un panel
  conectado a B recibió `refresh` al actualizar la asignación desde A tras
  28 segundos de espera. Al retirar al tutor desde A, B cerró con `1008`.

## Balanceo y recuperación de la API

El 25 de diciembre de 2026 se ejecutó el [laboratorio aislado](balanceador.md)
con HAProxy 3.2, dos procesos de APU 0.14.0, el panel y PostgreSQL 18.
La primera ejecución reveló una colisión al crear la tabla de versiones.
Tras inicializarla bajo el bloqueo de migraciones, el arranque conjunto
terminó sin errores de PostgreSQL.

- Las seis lecturas de una misma sesión se repartieron 3 y 3. El panel
  privado mostró la organización sintética y prohibió almacenar la respuesta.
- Se rechazaron el origen ajeno y el cierre de sesión sin CSRF. El intento
  13 de previsualización vacía recibió `429` y `Retry-After` de 300 segundos.
- Tras 28 segundos, el canal WSS recibió `refresh` desde la otra réplica.
  Retirar el permiso cerró el canal con `1008`.
- Después de retirar cada réplica, la otra atendió las seis lecturas. Sin
  réplicas la API respondió `503` y la portada `200`. Tras recuperar ambas,
  las seis lecturas volvieron a repartirse 3 y 3.

El 26 de diciembre se repitió el ensayo. Tras agotar el cupo de un cliente,
otro conectado desde una red distinta conservó el suyo. Al retirar el permiso
`UPDATE` sobre `attempt_windows`, ambas API siguieron respondiendo en
`/healthz`, pero HAProxy dejó de enviarles peticiones y devolvió `503`.
Tras restablecer el permiso, las consultas se repartieron 3 y 3 sin reinicios.

En otro ensayo del 26 de diciembre, `apu-migrate` preparó la base y las dos
réplicas usaron una cuenta independiente. Al concederle `UPDATE (action)`
sobre `audit_log` con las conexiones abiertas, HAProxy retiró ambas réplicas
y devolvió `503`. Al revocar el permiso reapareció el reparto 3 y 3. La
[prueba de roles](../backend/internal/database/deployment_test.go) cubre la
inicialización repetida, los permisos críticos y una migración ausente.

Quedan pendientes la infraestructura del proveedor, el origen de producción,
las condiciones de red reales y las mediciones de continuidad bajo carga.

## Pendiente antes de aceptar el MVP

Quedan las pruebas en staging y en hardware físico con permisos denegados,
ubicación aproximada, consumo de batería, desconexiones prolongadas y
restricciones del fabricante. También quedan las revisiones de seguridad,
privacidad, recuperación de claves y distribución. El mapa incorpora capas
urbanas locales de Bolivia. No se han activado cobros ni comandos remotos.
