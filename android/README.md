# APU para Android

La app vincula una instalación de prueba a una familia por código. La persona
que usa el teléfono comprueba los destinatarios, elige un alias y decide si
acepta. Puede comprobar el estado o terminar el vínculo desde la misma app.
La versión 0.6.1 conserva la ubicación opcional y los avisos de zona. En
depuración permite compartir informes manuales y configurar límites locales.
La variante `personal` permite [pausar aplicaciones sin administrar el teléfono](../docs/android-bloqueo-personal.md)
desde Android 9, incluso sin vincularse. La variante `managed` añade
[bloqueo local en un emulador administrado](../docs/android-bloqueo-administrado.md).
La cámara y los mensajes quedan fuera de esta versión.

## Compilar

Se necesitan JDK 17, [Android SDK](https://developer.android.com/studio) con
la plataforma 36, Build Tools 35.0.0 y Platform Tools. Usa un emulador o
un teléfono de pruebas con Android 8.0 o superior (API 26). Configura
`ANDROID_HOME` o indica `sdk.dir` en `local.properties`.

En PowerShell, ejecuta lo siguiente desde `android/`.

```powershell
.\gradlew.bat :app:assembleDebug :app:testDebugUnitTest :app:lintDebug
```

En Linux y macOS usa `bash gradlew` con las mismas tareas. El wrapper utiliza
Gradle 8.14.3 y valida la suma de la distribución. La salida normal es
`app/build/outputs/apk/debug/app-debug.apk`. La firma de depuración es local
al entorno de compilación. Una clave de depuración distinta impide actualizar
en el mismo dispositivo. Desvincula antes de desinstalar una versión anterior.

Para comprobar también los cuatro APK finales en Linux con las herramientas
del SDK, ejecuta desde `android/` lo siguiente.

```sh
bash gradlew :app:assembleDebug :app:assembleRelease :app:lintDebug :app:lintRelease
bash gradlew -PapuManagedTests=true :app:assembleManaged :app:assembleManagedAndroidTest :app:lintManaged :fixture:assembleDebug :fixture:lintDebug
bash gradlew -PapuPersonalTests=true :app:assemblePersonal :app:assemblePersonalAndroidTest :app:lintPersonal
java scripts/NavigationContrast.java --self-test
bash scripts/verify-apks.sh
```

El guion verifica la firma de depuración, las identidades de los paquetes,
las opciones de copia de seguridad y tráfico en claro del manifiesto, las
vinculaciones a servicios sensibles y la lista de permisos tras la fusión
de las dependencias. Solo se acepta `PACKAGE_USAGE_STATS` en las tres variantes
de laboratorio. `SYSTEM_ALERT_WINDOW` se admite solo en `personal` y el
receptor de administración solo en `managed`.
El guion muestra la suma SHA-256 de cada archivo. El APK de distribución
se genera sin firma y no está preparado para publicación.

Los pasos para [medir el contraste de la pausa](../docs/android-bloqueo-personal.md#contraste-de-la-pausa)
usan únicamente imágenes de un emulador de prueba. En un teléfono autorizado,
el [kit de APU Personal](lab/personal/LEEME.md) permite comprobar la pantalla
y registrar el resultado sin extraer imágenes.

## Probar con el servidor local

1. Arranca los [servicios locales](../docs/docker.md) desde la raíz del
   repositorio con `docker compose up -d --build`. Crea una organización y una
   familia sintéticas. Comprueba que la API está disponible en el puerto 8081.
2. Conecta un emulador o un teléfono de pruebas con depuración USB autorizada.
   Desde `android/` ejecuta estos comandos. Si cambiaste el puerto del servidor,
   ajusta el segundo puerto de `adb reverse`.

```sh
adb reverse tcp:8081 tcp:8081
adb install -r app/build/outputs/apk/debug/app-debug.apk
```

3. Entra en `/admin` o `/familia`, elige la familia y genera un código.
   Introduce los 16 caracteres en APU antes de cinco minutos. Se admiten
   guiones y espacios. Pulsa **Revisar vínculo**.
4. Comprueba los nombres. Si algo no coincide, pulsa **Cancelar**. Para
   continuar, elige un alias sin datos personales, marca la aceptación y
   pulsa **Vincular teléfono**. Comprueba que el panel muestra un único
   teléfono y el estado de la app indica **Sin módulos activos**.
5. Vuelve a abrir la app y comprueba el vínculo. Prueba **Desvincular teléfono**
   y confirma que la instalación desaparece del panel. Al terminar, retira
   el reenvío con `adb reverse --remove tcp:8081`.

El servidor del equipo está disponible en el bucle local del teléfono mientras
dure el reenvío. Úsalo solo con un dispositivo y datos de pruebas.
En la versión de depuración con la URL local exacta, WorkManager puede
intentar el envío por USB sin esperar a que Android valide Internet. Se
mantienen la verificación de permisos y vínculo, el límite de una hora sin
confirmación y las esperas crecientes entre reintentos. Para cualquier URL
remota se exige una red conectada. Si se pierde
la conexión tras confirmar, usa **Comprobar vínculo** antes de pedir otro código.
Si la administración retiró el teléfono o se perdió su clave, revisa la hora
del dispositivo y el estado en el panel antes de olvidar el registro local.
Olvidarlo en el teléfono por sí solo no libera una plaza en el servidor.

## Compartir ubicación en un entorno de prueba

1. Configura la [clave independiente de ubicación](../docs/api/ubicacion.md)
   antes de arrancar el backend. Usa una instalación de emulador sin datos reales.
2. En la familia del panel, pulsa **Solicitar ubicación**. En el teléfono
   pulsa **Comprobar vínculo**. Revisa los destinatarios y el plazo indicado.
3. Puedes rechazar el permiso o aceptar y elegir si también permites zonas.
   Android admite ubicación aproximada o precisa. Mantén activadas las
   notificaciones para que la captura sea visible.
4. Con la notificación activa, comprueba el mapa con una posición de prueba.
   Por ejemplo, `adb emu geo fix -68.1339 -16.4956` envía longitud y latitud
   al emulador de Android. La primera lectura puede tardar.
5. Si autorizaste zonas, selecciona un punto y pulsa **Crear zona aquí**.
   Tras la primera posición fiable, los cambios de lado aparecen en el panel.
6. Usa **Detener** en la notificación. Se detiene la captura, se programa
   la limpieza de la cola cifrada y se reintenta la retirada hasta confirmarla.
   Mientras el servidor no reciba la retirada, el historial puede seguir
   visible. También puedes detener el permiso desde el panel.

La app solicita lecturas por minuto mientras el servicio está activo. El
sistema puede entregarlas con otra frecuencia. Se conservan hasta 120 lotes
pendientes en Room. Se descartan los que tengan una hora o más al procesar
la cola. Una hora sin verificar la autorización detiene la captura. Un
reinicio del proceso nunca reanuda la ubicación por sí solo.

## Revisar el tiempo de uso

1. Usa una instalación de depuración en Android 9 o posterior, sin cuentas
   personales, y la API local con `APU_FIELD_ENCRYPTION_KEY`. Vincula por
   código. La ubicación puede permanecer desactivada.
2. Pulsa **Tiempo de uso**. Lee el alcance y abre los ajustes de acceso de
   uso. Si decides activarlo, elige **APU Familia** y vuelve a la app.
3. Elige **Hoy** o **Ayer**. Con **Definir una meta diaria** puedes comparar
   los minutos de hoy con un objetivo local. La meta no se envía ni limita
   aplicaciones. Activa solo las opciones que quieras revisar.
   Pulsa **Ver en este teléfono**. Si Android no conserva datos suficientes,
   prueba en un teléfono de laboratorio tras apagar y encender la pantalla.
4. Revisa los minutos, los destinatarios y los datos opcionales. Descarta la
   vista previa o pulsa **Compartir este informe**. Cada envío reemplaza el
   informe de esa fecha. No hay envíos automáticos.
5. En `/admin` o `/familia` abre la familia y elige **Tiempo de uso** bajo
   **Dispositivos**. Actualiza los informes y selecciona un día. Comprueba
   la cobertura semanal y que solo se muestran los datos elegidos.
6. En el teléfono puedes **Borrar mis informes** y retirar el acceso en
   Ajustes. Son acciones independientes. Si la red falla, comprueba el estado
   del vínculo antes de repetir la operación.

Consulta las [reglas de cálculo y conservación](../docs/api/tiempo-de-uso.md)
y el [diagnóstico para teléfonos físicos](../docs/pruebas-ubicacion-android.md).

## Probar límites y horarios

1. En Android 9 o posterior, abre **Tiempo de uso → Límites y horarios**.
   Elige una aplicación y los minutos diarios o añade un descanso general.
   Selecciona los días de inicio. Las horas se interpretan en Bolivia.
   Para dar más minutos el fin de semana, guarda la primera regla de lunes
   a viernes y pulsa **Añadir otro horario**. Sábado y domingo quedan libres.
2. Para importar una propuesta, pulsa **Usar código de horario**. Introduce
   `UYR-JK8-Y8U` o elige **Consultar propuesta familiar** tras enviarla desde
   el panel. Revisa los días, los minutos y las horas antes de guardarla.
3. Activa los avisos si los necesitas. Un descanso sin presupuesto funciona
   sin acceso de uso. Con minutos activos hace falta ese permiso. El botón
   de la notificación detiene la sesión. Tras editar debes volver a activarla.

En `debug` los [límites](../docs/api/limites-horarios.md) generan avisos
y el temporizador del sistema es independiente. En `personal` también puedes
elegir qué aplicaciones cubrir con la [pantalla de pausa](../docs/android-bloqueo-personal.md).
Para probar el modo local usa **Usar límites sin vincular** en la primera
pantalla. En el laboratorio `managed`
con APU como administrador del dispositivo o perfil, pulsa **Elegir qué bloquear**,
marca las aplicaciones y confirma. **Detener y liberar** termina la sesión.
En un emulador desechable con las dos APK instaladas se pueden comprobar
ambos estados del permiso con `APU_TEST_EMULATOR=1 bash scripts/verify-emulator.sh limits`.
El escenario `usage` también prueba la consulta firmada de una propuesta.

Para medir un aviso real en un emulador desechable, usa
`APU_TEST_EMULATOR=1 bash scripts/verify-emulator.sh threshold`. Necesita la
aplicación de Ajustes de la imagen estándar, pantalla encendida durante al
menos dos minutos y una instalación vacía. Abre Ajustes y espera el siguiente
minuto de uso de esa aplicación con el reloj del sistema. Verifica el aviso,
su privacidad en pantalla bloqueada y la parada de la sesión. No ejecutes
el caso durante el cambio de fecha de Bolivia.

## Configuración y privacidad

- `debug`, `personal` y `managed` utilizan `http://127.0.0.1:8081/api/v1/`. La excepción HTTP solo
  cubre esa dirección de bucle local. Para un servidor de prueba HTTPS, define
  `APU_ANDROID_API_BASE_URL` con el formato `https://servidor/api/v1` antes de
  compilar. No se aceptan credenciales, parámetros ni fragmentos en la URL.
- `release` bloquea HTTP y las capturas de pantalla. Sin URL configurada
  apunta a un dominio reservado inválido. No se ha configurado firma de
  distribución ni se ha publicado la app.
- La clave privada se crea en [Android Keystore](https://developer.android.com/privacy-and-security/keystore).
  El UUID de vínculo se guarda en el directorio excluido de copias. El código y los
  nombres permanecen en memoria durante el flujo. El servidor conserva la
  clave pública mientras exista el vínculo. Consulta el
  [contrato de emparejamiento](../docs/api/emparejamiento.md).
- Para la ubicación, la clave de la cola es distinta por consentimiento. Las
  retiradas pendientes conservan los identificadores necesarios para reintentar.
  La app no solicita `ACCESS_BACKGROUND_LOCATION` ni acceso a la cámara.

## Pruebas

Las pruebas JVM cubren el consentimiento, el vencimiento, los reintentos,
la doble pulsación y la recuperación tras perder la respuesta. Para ejecutar
las pruebas instrumentadas en un emulador de pruebas, usa
`bash gradlew :app:connectedDebugAndroidTest` o su equivalente en Windows.
Comprueban el ciclo de vida de una clave en Keystore y la interfaz de
consentimiento con datos simulados. El recorrido manual anterior comprueba
la integración con el servidor de Go.

### Matriz de permisos

En un emulador Android desechable, sin cuentas ni datos personales, instala
ambos APK de pruebas indicados abajo. Desde `android/` y con `adb` en el
PATH puedes ejecutar el siguiente guion en Bash.

```sh
APU_TEST_EMULATOR=1 bash scripts/verify-emulator.sh core
APU_TEST_EMULATOR=1 bash scripts/verify-emulator.sh permissions
```

El guion selecciona un emulador local iniciado, comprueba sus propiedades
y fija su serie antes de cambiar permisos. Usa exclusivamente el paquete de
depuración. `core` exige las cinco pruebas de Keystore, interfaz de
vinculación y cola de ubicación. `permissions` prueba la ubicación denegada,
aproximada y precisa. Desde
Android 13 también prueba las notificaciones denegadas. Comprueba la
explicación de incompatibilidad en Android 8 y la vista previa con
acceso denegado y permitido a partir de Android 9. Restablece el acceso
de uso y retira los permisos de ubicación y notificaciones al salir.
Estas operaciones no deben aplicarse a un dispositivo personal.
Para verificar las restricciones del guion sin conectar ningún equipo,
ejecuta `bash scripts/tests/EmulatorGuard.Tests.sh` con un ADB simulado.

### Prueba integrada con pérdida de respuesta

Usa un emulador desechable sin instalación previa, con la imagen Android
estándar, ubicación activada y red activa. El servidor de pruebas comprueba
que los datos sean sintéticos y usa una base efímera que elimina al finalizar.
El teléfono no debe contener cuentas ni ubicaciones reales.

1. Compila las tareas `:app:assembleDebug` y `:app:assembleDebugAndroidTest`.
   Instala ambos APK en el emulador mediante `adb install -t`. El APK de
   instrumentación es `app/build/outputs/apk/androidTest/debug/app-debug-androidTest.apk`.
2. Configura `APU_TEST_DATABASE_URL` como indica la [guía de desarrollo](../docs/guia-desarrollo.md).
   Con el puerto local 8081 libre, desde `backend/` define `APU_TEST_EMULATOR=1`
   y ejecuta `go test -count=1 -timeout=12m -v -run '^TestEmulatorRoundTrip$' ./internal/httpapi`.
3. En otra terminal, antes de diez minutos, ejecuta estas órdenes. La de
   notificaciones se utiliza a partir de Android 13. Los permisos concedidos
   por ADB se limitan a la aplicación de pruebas en ese emulador.

```sh
adb reverse tcp:8081 tcp:8081
adb shell pm grant app.apu.familia.debug android.permission.ACCESS_COARSE_LOCATION
adb shell pm grant app.apu.familia.debug android.permission.ACCESS_FINE_LOCATION
adb shell pm grant app.apu.familia.debug android.permission.POST_NOTIFICATIONS
adb shell am instrument -w -e apuFixture yes -e class app.apu.familia.location.EmulatorRoundTripTest app.apu.familia.debug.test/androidx.test.runner.AndroidJUnitRunner
adb reverse --remove tcp:8081
```

La prueba también comparte y borra un informe sintético y verifica el
rechazo de un envío antiguo. Después introduce un punto sintético en la cola.
El servidor simula un fallo
después de confirmar el lote y otro antes de recibir la primera retirada.
El resultado esperado es `OK (1 test)` en Android y `PASS` en Go. No se
distribuyen las rutas de prueba en la API normal. La concesión manual de
permisos desde los diálogos del sistema debe validarse además en un teléfono.

Para probar el envío directamente desde los controles de tiempo de uso,
inicia **otra instancia** de la prueba de Go tras terminar la anterior. Con
un emulador vacío de Android 9 o posterior y el reenvío activo, ejecuta
`APU_TEST_EMULATOR=1 bash scripts/verify-emulator.sh usage`. La prueba
elige una meta, prepara el informe de hoy sin aplicaciones y confirma en
PostgreSQL que aún no se ha compartido. Después lo comparte, cancela el
borrado, comprueba que sigue visible y lo borra definitivamente. Verifica
`OK (1 test)` y `PASS`. Puedes usar `location` en lugar de `usage` en otra
ejecución para automatizar el recorrido de ubicación. Cada ejecución usa
una instalación sin vínculo y un servidor de prueba nuevo. Retira el
reenvío cuando termines.

## Interfaz

La aplicación adapta el [atlas de APU](../DESIGN.md) a Material 3 con una
columna desplazable, colores claros y oscuros y tamaño de texto del sistema.
Las curvas del encabezado se dibujan en Compose. Las fuentes
[Archivo](https://github.com/google/fonts/tree/main/ofl/archivo) y
[Barlow Condensed](https://github.com/google/fonts/tree/main/ofl/barlowcondensed)
se incluyen con sus licencias en [assets/licenses](app/src/main/assets/licenses/).
