# Pausas de aplicaciones en un teléfono personal

**APU Personal 0.6.1** es la variante de prueba `app.apu.familia.personal`.
Funciona desde Android 9 con el consentimiento de quien usa el teléfono.
Elige las aplicaciones en cada sesión. El panel familiar solo puede proponer
horarios para revisar en el teléfono.

## Activar y detener

1. En la primera pantalla pulsa **Usar límites sin vincular**. Si ya hay una
   familia vinculada abre **Tiempo de uso → Límites y horarios**.
2. Guarda un [límite diario o un descanso](api/limites-horarios.md). Los días
   y las horas se calculan en Bolivia. Un descanso general afecta únicamente
   a las aplicaciones que selecciones en el paso 4.
3. En **Bloqueo de aplicaciones**, revisa el acceso de uso y el permiso de
   [mostrarse sobre otras aplicaciones](https://developer.android.com/reference/android/Manifest.permission#SYSTEM_ALERT_WINDOW).
   Habilita también las notificaciones. Puedes elegir solo los avisos si
   prefieres no permitir la pantalla de pausa. Los avisos de un descanso
   sin minutos tampoco necesitan acceso de uso.
4. Pulsa **Elegir qué bloquear**. Revisa nombres e identificadores. Al empezar
   no hay ninguna aplicación marcada. Elige las que quieras y pulsa **Activar bloqueo**.
   Cancelar descarta la elección. Conceder los permisos por sí solo no inicia nada.
5. Si abres una aplicación elegida mientras le corresponde una pausa, verás
   el motivo y dos acciones. **Volver al inicio** lleva al inicio de Android
   y mantiene la sesión. **Detener y liberar** pone fin a todas las pausas.
   En pantallas horizontales anchas, las salidas aparecen al lado del motivo.
   Con letra muy grande puedes desplazar el contenido. También puedes
   detener desde la notificación o desde APU.

La pausa termina cuando desaparece el último motivo vigente. El tiempo
diario se renueva a medianoche. Si editas una regla, vuelves a vincular el
teléfono o quitas un permiso necesario, tendrás que iniciar otra sesión.
Para salir en caso de fallo, abre Ajustes y retira **Mostrar sobre otras
aplicaciones** a APU Personal. No hay reactivación automática al reiniciar.

## Alcance

- La [ventana de pausa](https://developer.android.com/reference/android/view/WindowManager.LayoutParams#TYPE_APPLICATION_OVERLAY)
  cubre la aplicación mientras está al frente. La aplicación puede continuar
  reproduciendo audio, recibiendo notificaciones y acumulando tiempo si
  Android sigue marcándola en primer plano. La
  [suspensión por Android](android-bloqueo-administrado.md) pertenece al
  laboratorio administrado.
- La detección consulta las transiciones de uso durante la sesión. Con
  la pantalla encendida comprueba el primer plano aproximadamente cada
  segundo y las reglas cada cinco segundos. Para incorporar eventos
  publicados tarde vuelve a calcular los últimos seis segundos desde
  un total provisional. Al iniciar la sesión admite hasta dos segundos
  de desfase si Android registra la salida de APU al cambiar de app.
  Una apertura anterior por sí sola no basta. Puede haber retrasos al
  abrir, cambiar o cerrar aplicaciones. Los eventos incompletos, pantallas
  divididas, ventanas flotantes, el ahorro de batería y las restricciones
  del fabricante pueden impedir que se muestre o retire a tiempo. Algunas
  aplicaciones ocultan las superposiciones. La persona conserva la salida.
- Se excluyen APU, las aplicaciones del sistema y servicios esenciales
  detectables como el inicio, teclado, llamadas, SMS y accesibilidad.
  La elección se comprueba contra el paquete y su fecha de instalación.
  Prueba únicamente con aplicaciones prescindibles. Nunca dependas de esta
  función para impedir el acceso a contenido o garantizar una hora exacta.
- La ventana identifica a APU y deja disponible la navegación del sistema.
  No hay servicio de accesibilidad, administrador ni lectura del contenido
  de otras ventanas. El primer plano se evalúa en memoria. Las reglas
  locales se guardan sin copia de seguridad, separadas de las familiares.
  Al vincular se ocultan las reglas locales hasta que termine el vínculo.
  Puedes eliminarlas desde el modo sin vincular. Consulta [privacidad](privacidad.md).
- El APK de pruebas usa firma de depuración. Los permisos especiales y el
  servicio de pausas quedan fuera de `release`. La distribución requiere
  evaluar políticas, privacidad, compatibilidad y consumo en equipos reales.

## Prueba en un teléfono

Usa solo un equipo propio o autorizado y una instalación de prueba. El
[kit](../android/lab/personal/LEEME.md) incluye una app de lectura sin
cuentas para probar el minuto diario, el descanso y las salidas. Sigue
sus instrucciones y anota los resultados en la
[matriz de 25 casos](../android/lab/personal/registro.csv). El diagnóstico
por USB permite verificar los paquetes del ensayo y sus permisos pertinentes.
Con `-Variant personal -Inspect -CheckDisplay` consulta también la preferencia
de tema, la navegación y la escala de letra del perfil activo. El diagnóstico
no toma capturas, concede permisos ni instala aplicaciones.

Para crear el ZIP desde `android/`, primero [compila y verifica](../android/README.md#compilar).
Utiliza las sumas SHA-256 verificadas de esta compilación.

```powershell
$personal = './app/build/outputs/apk/personal/app-personal.apk'
$reading = './fixture/build/outputs/apk/debug/fixture-debug.apk'
$hash = Read-Host 'SHA-256 de Personal'
$readingHash = Read-Host 'SHA-256 de Lectura de prueba'
./scripts/New-ApuPhoneKit.ps1 -Variant personal -ApkPath $personal -ExpectedSha256 $hash -ReadingApk $reading -ReadingSha256 $readingHash -Destination ./app/build/apu-personal.zip
```

## Pruebas automatizadas en emulador

Desde `android/`, con un único emulador desechable vacío llamado `apu35`
para API 35 o `apu28` para API 28, sin cuentas ni administración, ejecuta
estas órdenes. Las pruebas cambian permisos temporalmente y usan datos
sintéticos. Ejecuta exclusivamente en el emulador de laboratorio.

```sh
bash gradlew -PapuPersonalTests=true :app:assemblePersonal :app:assemblePersonalAndroidTest :fixture:assembleDebug
adb -e install -t app/build/outputs/apk/personal/app-personal.apk
adb -e install -t app/build/outputs/apk/androidTest/personal/app-personal-androidTest.apk
adb -e install -t fixture/build/outputs/apk/debug/fixture-debug.apk
APU_TEST_PERSONAL_EMULATOR=1 bash scripts/verify-personal.sh
```

El [guion](../android/scripts/verify-personal.sh) verifica el emulador y
las huellas de los APK instalados. Al salir restablece los dos accesos
especiales y, en Android 13 o posterior, retira las notificaciones.
También se puede ejecutar un caso con `permissions`, `interruptions`, `choice`, `offline`,
`timer`, `minute`, `unlink` o `revoke`. Los casos instrumentados están en
[PersonalPauseTest](../android/app/src/androidTest/java/app/apu/familia/limits/PersonalPauseTest.kt).

### Contraste de la pausa

Lectura de prueba conserva el foco mientras APU cubre el contenido. Desde
Android 15 las [barras del sistema](https://developer.android.com/develop/ui/views/layout/edge-to-edge)
pueden mostrar el fondo de la actividad. Lectura usa el fondo y los iconos
correspondientes al tema del teléfono. APU deja que Android y la aplicación
que tiene el foco gestionen la barra al cubrir otras aplicaciones.

Las [pruebas de la paleta](../android/app/src/test/java/app/apu/familia/ui/ThemeContrastTest.kt)
verifican en ambos temas una relación mínima de 4,5 a 1 para los pares de
texto y fondo evaluados y de 3 a 1 para los contornos de los controles.
Comprueban también que los recursos de Lectura elijan la apariencia adecuada
de las barras. Para medir lo que dibuja Android, usa el emulador vacío ya
verificado, con tres botones y fondo uniforme. Este ejemplo corresponde a
una pantalla vertical de 480 × 800 píxeles con una barra inferior de 60 píxeles.

```sh
adb -e shell cmd uimode night yes
adb -e shell settings put system font_scale 1.30
APU_TEST_PERSONAL_EMULATOR=1 APU_LIMIT_CAPTURE=yes bash scripts/verify-personal.sh choice
adb -e exec-out run-as app.apu.familia.personal cat cache/personal-rest.png > /tmp/apu-pausa.png
java scripts/NavigationContrast.java bottom 60 /tmp/apu-pausa.png
```

Repite con `night no` y `font_scale 1.0`. Usa la imagen original sin escalar
y especifica el borde (`bottom`, `left` o `right`) y su grosor real. El
[medidor](../android/scripts/NavigationContrast.java) trabaja sin conexión.
Compara los dos colores sólidos más frecuentes en cada tercio de la barra.
La prueba falla si falta una tecla o si el contraste estimado de alguna
queda por debajo de [3 a 1](https://www.w3.org/WAI/WCAG22/Understanding/non-text-contrast.html).
Es una comprobación acotada al emulador. Los gestos, las barras translúcidas
sobre contenido variable y la apariencia en equipos físicos requieren
revisión visual. Descarta el emulador al terminar.
