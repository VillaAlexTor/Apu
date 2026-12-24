# Pruebas en teléfonos físicos

Esta guía complementa la [evidencia en emuladores](evidencia-mvp.md).
Los casos siguen pendientes hasta que un responsable documente el resultado
en un teléfono de pruebas. No se han validado el consumo de batería ni
las restricciones de fabricantes.

Para probar límites y descansos sin servidor usa el [kit de APU Personal](android-bloqueo-personal.md#prueba-en-un-teléfono)
y su [registro independiente](../android/lab/personal/registro.csv).
Incluye una [revisión de la pantalla](../android/lab/personal/LEEME.md#comprobación-de-pantalla)
para verificar la navegación, el contraste y las salidas en ambos temas. El kit
siguiente corresponde a `debug` y a pruebas con el servidor local.

## Preparar el paquete de laboratorio

Desde `android/`, después de [verificar los APK](../android/README.md#compilar),
usa la huella de depuración que imprimió `verify-apks.sh`. El siguiente
ejemplo de PowerShell utiliza un archivo nuevo en la carpeta de compilación.

```powershell
$apk = './app/build/outputs/apk/debug/app-debug.apk'
$hash = Read-Host 'SHA-256 de depuración obtenido en la verificación'
./scripts/New-ApuPhoneKit.ps1 -ApkPath $apk -ExpectedSha256 $hash -Destination ./app/build/apu-laboratorio.zip
./scripts/tests/PhoneKit.Tests.ps1 -ApkPath $apk
```

El ZIP incluye el APK, su suma, el diagnóstico, [las instrucciones para
el teléfono](../android/lab/LEEME.md) y una [hoja de resultados](../android/lab/registro.csv)
con 23 casos pendientes. No incluye ADB, servidor ni credenciales. Guarda
las hojas rellenadas fuera del repositorio. El guion comprueba el APK
antes y después de comprimirlo y no reemplaza un ZIP existente.

## Preparación

Usa un teléfono propio de laboratorio, una organización de prueba y una
familia ficticia. Configura un proveedor de ubicaciones simuladas antes de
activar cualquier permiso y comprueba que no se envíen posiciones reales.
Si no puedes garantizar datos sintéticos, realiza el caso en un emulador.

Registra versión de APU, modelo, versión de Android, nivel de parche,
configuración de energía, duración y resultado. Omite ubicaciones, nombres,
credenciales, direcciones de red e identificadores de instalación. Comprueba
la suma del APK. Sigue la [guía de instalación](../android/README.md) y el
[flujo del panel](api/ubicacion.md).

## Diagnóstico USB sin cambios en el teléfono

Usa PowerShell 7.2 o posterior con las
[Platform Tools de Android](https://developer.android.com/tools/releases/platform-tools)
y un único [teléfono de pruebas autorizado](https://developer.android.com/studio/run/device).
Desde la raíz del proyecto, el primer comando comprueba la conexión, el
segundo consulta los permisos del perfil activo y compara el APK de
depuración instalado, y el tercero valida el diagnóstico con un ADB ficticio.

```powershell
./android/scripts/Test-ApuPhone.ps1
./android/scripts/Test-ApuPhone.ps1 -Inspect -ApkPath ./android/app/build/outputs/apk/debug/app-debug.apk
./android/scripts/tests/PhonePreflight.Tests.ps1
```

Ajusta la ruta del APK al archivo de la compilación concreta. Se puede
indicar la ruta de [ADB](https://developer.android.com/tools/adb) con
`-AdbPath`. El script no instala, concede permisos ni habilita reenvíos.
Separa equipo ausente, no autorizado, sin conexión, emulador y varios
equipos. Solo inspecciona una conexión USB con transporte identificado.
No muestra serie, procesos, eventos, nombres de redes ni posiciones.

Si aparece `ProfileUnknown` no se pudo identificar el perfil de Android
en uso. `ProfileChanged` indica que cambió durante la consulta o que los
datos de instalación se contradicen. Repite la comprobación desde el
perfil de pruebas. `UsbNotConfirmed` puede indicar una conexión inalámbrica
o un cambio de equipo durante el diagnóstico.

`UsbConnected` acredita conexión, no una prueba funcional. `Match` compara
los bytes del APK instalado con el archivo local elegido. `Unknown` o
`Unreadable` dejan esa comprobación pendiente. En Android anterior a 13,
`CheckChannel` recuerda revisar el canal de notificaciones manualmente.
También hay que comprobarlo en Android 13 o posterior aunque se haya
concedido el permiso de notificaciones.

## Permisos, visibilidad y pérdida de red

| Acción | Resultado esperado |
|---|---|
| Vincular por código y solicitar desde el panel | El teléfono explica quién puede consultar la ubicación y por cuánto tiempo. Las zonas están desmarcadas. |
| Rechazar la solicitud o denegar la ubicación | No hay servicio de captura ni aparece un punto. Tras denegar el permiso del sistema se puede volver a decidir. |
| Denegar las notificaciones o desactivar su canal | La app no inicia la captura. Si estaba activa debe detenerse al comprobar el permiso. |
| Permitir solo ubicación aproximada | La app respeta la elección y muestra la precisión que reciba. Una lectura ambigua no dispara eventos de zona. |
| Aceptar ubicación sin zonas | Se muestra el mapa sin el editor de zonas. El servidor rechaza la creación de una zona. |
| Apagar la pantalla y volver a abrir la app | Se conserva la acción visible para detener. Revisar intervalos de envío y restricciones del fabricante. |
| Interrumpir la conexión, enviar dos puntos ficticios y recuperarla | Se revalida el vínculo antes de reenviar. Cada punto se muestra una sola vez. |
| Mantener la conexión interrumpida una hora | Se detiene la captura al comprobar la autorización. No se reenvían lotes caducados. |
| Detener desde la notificación sin conexión | Cesa la captura local. La retirada se confirma al volver la red. El historial deja de estar disponible tras la confirmación del servidor. |
| Detener desde el panel mientras el teléfono está desconectado | El panel pierde el acceso. Al reconectar se rechaza el permiso anterior y se limpia la cola. |
| Cerrar el proceso o reiniciar el teléfono | La captura no se reanuda sola. Al abrir la app se tramitan las retiradas pendientes. |
| Retirar al tutor mientras tiene el mapa abierto | Se cierra el canal autorizado. La siguiente consulta no devuelve posiciones. |

## Tiempo de uso en la versión de depuración

El teléfono de laboratorio debe tener exclusivamente actividad sintética.
Usa [el flujo manual](../android/README.md#revisar-el-tiempo-de-uso) en
Android 9 o posterior y repítelo al menos en un segundo fabricante.

| Caso | Comprobación esperada |
|---|---|
| Conservar el acceso especial denegado | Se explica cómo habilitarlo. El vínculo y la ubicación funcionan por separado. |
| Activar el acceso y revisar hoy | Los detalles por aplicación y el estado empiezan desmarcados. Descartar o cambiar de aplicación elimina la vista previa. |
| Apagar y encender la pantalla y usar dos aplicaciones ficticias | Anotar solo los minutos agregados. Comparar con un cronómetro y registrar intervalos ausentes, bloqueo o pantalla dividida. |
| Compartir sin detalles | La familia autorizada recibe solo el resumen. El panel distingue cero minutos de un día ausente. |
| Reemplazar con detalles y batería | Se muestra un único informe para el día. Verificar que coincide con la vista previa y que no aparecen identificadores de paquetes ni redes. |
| Elegir ayer | El estado actual del equipo no se incluye. Cambiar la zona del teléfono no modifica la fecha de Bolivia del informe. |
| Interrumpir Internet antes de enviar | No confirmar éxito sin respuesta. Reconectar y revisar el estado sin reenvío automático. |
| Retirar el acceso desde Ajustes | Se descarta la vista previa. Se conserva la opción de borrar lo ya compartido. |
| Borrar con la suscripción pausada | La instalación firmante puede borrar. Tras reanudar y actualizar ya no hay informes. |
| Desvincular desde el panel | Se pierde el acceso al informe y la instalación no puede enviar otro. |

## Límites y horarios

Sigue la [guía del paquete](../android/lab/LEEME.md) con una aplicación
de ensayo y una familia sintética. Incluye el aviso de un minuto, el cambio
de día en Bolivia, el rechazo del permiso de uso, la parada desde la
notificación y la retirada de acceso durante una sesión. Comprueba que las
reglas se conservan al reabrir y se eliminan al desvincular. Repite tras
reiniciar el teléfono y verifica que no se inicia la sesión por sí sola.
El emulador solo valida la lógica y las interacciones del laboratorio.

## Consumo

Compara dos intervalos iguales de al menos una hora en el mismo equipo,
con igual estado inicial de carga, pantalla y red. En el primero mantén el
vínculo sin enviar ubicación. En el segundo, con autorización explícita,
usa la misma secuencia sintética durante todo el intervalo. Evita que el
cable USB cargue la batería durante la medición. Utiliza un servidor de
pruebas HTTPS para este caso, sin depender del reenvío por USB.

Registra el cambio de carga, número de lecturas entregadas, retrasos de
sincronización y cierres del proceso. Repite con ahorro de batería y tras
un intervalo de desconexión. El emulador no sirve para extrapolar consumo.

Repite con ubicación detenida y tres condiciones de tiempo de uso. Primero
con acceso denegado, después con acceso concedido sin consultas y finalmente
con cinco vistas previas manuales distribuidas durante la hora. Añade una
cuarta medición con un límite por aplicación y los avisos activos. Mantén
idénticos los minutos de pantalla, brillo, carga inicial y carga de trabajo.
Registra diferencias en puntos porcentuales por hora y repite los intervalos.
Usa el [perfilador de energía de Android](https://developer.android.com/topic/performance/power/setup-battery-historian)
si el equipo lo permite. No adjuntes volcados del sistema. Contrasta los
resultados con las políticas de permisos antes de habilitar la distribución.

| Sistema y versión de APU | Condición | Duración | Carga inicial y final | Diferencia por hora | Resultado e incidencias |
|---|---|---|---|---|---|
| Pendiente en hardware | Sin mediciones | — | — | — | Pendiente |

## Cierre

Detén la ubicación, borra los informes y retira el acceso de uso de Android.
Confirma la retirada en el panel y desvincula el equipo.
Retira el reenvío de ADB si se configuró. Elimina el entorno de pruebas
siguiendo su procedimiento de limpieza. Conserva solo resultados agregados
y las incidencias reproducibles sin datos personales.
