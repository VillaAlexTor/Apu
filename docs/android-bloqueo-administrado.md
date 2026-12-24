# Bloqueo local en Android administrado

APU Familia 0.5.0 incluye una variante de laboratorio llamada `managed`.
Permite pausar aplicaciones con [la política de suspensión de Android](https://developer.android.com/reference/android/app/admin/DevicePolicyManager#setPackagesSuspended(android.content.ComponentName,%20java.lang.String%5B%5D,%20boolean)).
La prueba requiere Android 9 o superior, APU como propietario del dispositivo
o perfil y la confirmación de la persona que lo usa. Se limita al perfil
administrado. Instalar el APK o activar un administrador básico resulta
insuficiente. Reserva la prueba para un emulador desechable sin cuentas.

| Variante | Identificador | Funciones de límites |
|---|---|---|
| `debug` | `app.apu.familia.debug` | Reglas y avisos voluntarios. En equipos personales se pueden configurar los temporizadores de Bienestar digital por separado. |
| `personal` | `app.apu.familia.personal` | [Pantalla de pausa local](android-bloqueo-personal.md) con permiso de superposición y salida en el propio teléfono. |
| `managed` | `app.apu.familia.managed` | Reglas y avisos, con suspensión opcional al estar administrado. APK de prueba firmado con la clave de depuración y marcado `testOnly`. |
| `release` | `app.apu.familia` | Excluye el administrador, el servicio de avisos y el acceso de uso. |

## Activación y salida

1. En **Tiempo de uso → Límites y horarios** guarda un presupuesto diario,
   un descanso por aplicación o un descanso general. Consulta las
   [reglas de días y horarios](api/limites-horarios.md).
2. Activa las notificaciones de APU. Con presupuestos de minutos activos,
   permite también el acceso de uso. Para descansar por horario basta con las
   notificaciones. Detén los avisos si ya hay una sesión en curso.
3. Pulsa **Elegir qué bloquear**. Revisa el nombre y el paquete antes de
   marcar cada aplicación, hasta 32. Empieza sin ninguna seleccionada. Un
   descanso general cubre exclusivamente las aplicaciones marcadas.
4. Pulsa **Activar bloqueo**. Durante una suspensión Android impide abrir la
   aplicación y oculta sus notificaciones. El estado indica cuántas están
   en pausa y si Android rechazó alguna suspensión.
5. Pulsa **Detener y liberar** en APU o en su notificación para terminar la
   sesión. Una edición de reglas, la desvinculación local o la pérdida de
   permisos necesarios también interrumpen la sesión. Cada nueva activación
   requiere otra selección. Una propuesta del panel nunca activa una sesión.

## Cuándo se libera una aplicación

El día comienza a medianoche en `America/La_Paz`. Si se agota el presupuesto,
la suspensión por minutos dura hasta el día siguiente. Una lectura incompleta
posterior no restablece esos minutos. Un descanso empieza a la hora indicada
y termina al alcanzar su hora final. Si pasa de medianoche, cuenta el día
de inicio. Cuando coinciden varios motivos se espera al final de todos.

Por ejemplo, una aplicación agota su tiempo el lunes por la tarde y entra
en descanso desde el lunes a las 22:00 hasta el martes a las 07:00. El
presupuesto se renueva a medianoche. El descanso la mantiene en pausa hasta
las 07:00, salvo que la persona termine antes la sesión.

El servicio visible comprueba las reglas aproximadamente cada 15 segundos.
Con la pantalla apagada deja de contar uso y revisa los horarios cada 30
segundos si el sistema se lo permite. Android puede retrasar las comprobaciones
y [las alarmas de recuperación](https://developer.android.com/develop/background-work/services/alarms).
Los tiempos de uso dependen de los eventos que entregue Android.

## Seguridad y recuperación

- Solo se admiten aplicaciones de usuario con lanzador en el perfil actual.
  Se excluyen APU, los administradores, las aplicaciones del sistema, los
  paquetes de identidad compartida y los servicios detectados de inicio,
  teléfono, SMS, teclado y accesibilidad. Android puede excluir otros paquetes.
  Se vuelve a comprobar la instalación al aplicar la política.
- La selección dura una sesión en memoria. Antes de suspender, APU registra
  el paquete y la fecha de instalación en un archivo privado excluido de
  copias. Al liberar borra la entrada. El registro permite recuperar una
  operación interrumpida y se limita a las solicitudes de APU. Las suspensiones
  detectadas antes de empezar quedan fuera. El panel y la API carecen de
  acceso a ese registro.
- Una alarma de recuperación comprueba si la sesión sigue respondiendo.
  Al iniciar el proceso, al reiniciar Android después del desbloqueo o al
  actualizar la aplicación, APU intenta liberar lo pendiente. El arranque
  nunca autoriza una sesión nueva.
- **Si Android fuerza el cierre, una suspensión puede persistir.** Abre APU
  para recuperar el registro. Si ves **Liberación pendiente**, pulsa
  **Reintentar liberación**. Conserva los datos de la aplicación mientras
  haya entradas pendientes. Si falla la recuperación del entorno de prueba,
  descarta el emulador. El bloqueo es experimental y puede interrumpirse.
- Esta variante carece de receptor de órdenes remotas, superposición de
  pantalla y servicio de accesibilidad. El kit para teléfonos excluye
  `managed` y la aplicación de lectura.

## Prueba reproducible en un emulador desechable

Usa el [entorno Android](../android/README.md) en Linux con `ANDROID_HOME`,
`sha256sum` y `adb` en el PATH. Inicia un único emulador Android estándar
sin cuentas ni propietario. El nombre del
AVD debe ser `apu` seguido de la API, por ejemplo `apu30` para Android 11.
Utiliza solo las compilaciones locales de esta revisión. Ejecuta desde
`android/` con el emulador desbloqueado y mantén la pantalla activa durante
la medición. Evita el cambio de fecha de Bolivia. Si tienes el ZIP del
emulador, descomprímelo, ejecuta `sha256sum -c SHA256SUMS.txt` en su carpeta
y empieza con las órdenes de instalación. El ZIP ya incluye los tres APK.

```sh
bash gradlew -PapuManagedTests=true :app:assembleManaged :app:assembleManagedAndroidTest :fixture:assembleDebug
adb -e install -t app/build/outputs/apk/managed/app-managed.apk
adb -e install -t app/build/outputs/apk/androidTest/managed/app-managed-androidTest.apk
adb -e install -t fixture/build/outputs/apk/debug/fixture-debug.apk
APU_TEST_MANAGED_EMULATOR=1 bash scripts/verify-managed.sh all
```

El [guion](../android/scripts/verify-managed.sh) comprueba el emulador, la
API, el usuario, las marcas de prueba y el estado previo de APU. Compara los
tres APK instalados con las sumas SHA-256 de los archivos locales. Después
asigna temporalmente la propiedad de ese emulador a APU, ejecuta las
[pruebas instrumentadas](../android/app/src/androidTest/java/app/apu/familia/limits/ManagedLimitsTest.kt)
y retira el administrador de prueba al salir. La aplicación de lectura
carece de permisos y sirve como destino. Se pueden repetir grupos aislados
con `choice`, `policy`, `permission`, `timer` o `minute` en lugar de `all`.
El caso `permission` retira el acceso de uso del APK de laboratorio con el
selector abierto. Comprueba que APU explica cómo recuperarlo y que la sesión
queda inactiva.

Verifica la ausencia de fallos y pruebas omitidas, la retirada final del
administrador y el cierre del emulador. El flujo de integración continua
compila y comprueba los manifiestos, la lógica y las protecciones del guion.
Las pruebas con propietario se ejecutan aparte en un emulador temporal.
