# APU Personal · Prueba en Android

Este kit contiene una compilación de prueba para Android 9 o posterior.
Se puede usar sin familia ni servidor. El APK de lectura sirve para medir un
límite sin abrir aplicaciones personales. La pantalla de pausa es voluntaria.
Puede tardar unos segundos en aparecer y no suspende el proceso, el audio ni
las notificaciones. El sistema o una aplicación protegida pueden ocultarla.

## Preparación

1. Usa un teléfono de prueba propio o autorizado. Extrae el ZIP. Conserva
   `registro.csv` en el equipo y anota solo resultados agregados. Evita
   nombres de personas, datos de cuentas, capturas y números de serie.
2. En el equipo con PowerShell 7.2 y [Platform Tools](https://developer.android.com/tools/releases/platform-tools)
   comprueba las dos sumas de `SHA256SUMS.txt`. Habilita la depuración USB en
   el teléfono y autoriza únicamente el equipo de pruebas. Conecta un solo
   dispositivo. El diagnóstico comprueba el transporte USB y no cambia permisos.
3. Ejecuta en la carpeta extraída y continúa si aparece `UsbConnected`.

```powershell
Get-FileHash ./apu-familia-personal.apk, ./lectura-prueba.apk -Algorithm SHA256
./Test-ApuPhone.ps1 -Variant personal
```

Instala únicamente si no hay una versión anterior de esos paquetes. Una
firma distinta requiere conservar los datos previos y revisar la instalación,
sin forzar la sustitución. La app de lectura está marcada para pruebas.

```powershell
adb -d install ./apu-familia-personal.apk
adb -d install -t ./lectura-prueba.apk
./Test-ApuPhone.ps1 -Variant personal -Inspect -ApkPath ./apu-familia-personal.apk -ReadingApk ./lectura-prueba.apk
```

Verifica que `InstalledApk` y `ReadingApk` indiquen `Match`. Si alguna
comprobación falla, detén la prueba. `UsageAccess` y `OverlayAccess` muestran
el último estado consultado. Si aparece `Unknown`, verifícalo en Ajustes.
Desconecta el cable si vas a medir batería. No necesitas reenvío de puertos
para el modo personal.

### Comprobación de pantalla

Si quieres registrar las preferencias de pantalla, ejecuta este diagnóstico
opcional mientras esté conectado el mismo teléfono.

```powershell
./Test-ApuPhone.ps1 -Variant personal -Inspect -CheckDisplay
```

`NavigationMode` indica tres botones, dos botones o gestos. `ThemePreference`
indica la preferencia guardada, que puede ser automática o programada.
`FontPercent` indica la escala de letra. Confirma el aspecto en la pantalla,
especialmente si el fabricante devuelve `Unknown` o un valor vacío.
El diagnóstico no toma capturas ni cambia la configuración.

## Prueba de uso

1. Abre **APU Personal → Usar límites sin vincular**. Elige **Añadir descanso
   general**, incluye hoy y configura un intervalo que termine dentro de
   unos minutos. Las horas se interpretan en Bolivia. Guarda.
2. Prueba primero los avisos con el acceso de uso denegado. Detén los avisos.
   Lee la explicación del bloqueo. Permite el acceso de uso, mostrar sobre
   otras aplicaciones y las notificaciones desde los controles de APU. Si
   Android te muestra una lista, elige únicamente **APU Personal**. Si tu
   teléfono restringe el permiso, conserva los avisos y anota la limitación.
3. Abre **Elegir qué bloquear**. Selecciona únicamente **Lectura de prueba**
   (`app.apu.lab.reading`). Cancela y comprueba que la selección vuelve a
   estar vacía. Vuelve a elegirla y pulsa **Activar bloqueo**.
4. Abre Lectura. La pantalla identificada como **APU Personal** debe mostrar
   el motivo. Pulsa **Volver al inicio** y abre otra aplicación de prueba.
   Debe seguir disponible. Vuelve a Lectura y espera al final del intervalo.
   Anota el retraso. **Detener y liberar** termina toda la sesión.
5. Retira el descanso y crea un límite para Lectura de un minuto más que el
   uso acumulado hoy. Confirma el bloqueo de nuevo, abre Lectura y compara
   con un cronómetro. Al aparecer la pausa, detén la sesión desde la
   notificación. El tiempo se calcula con los eventos que ofrece Android.
6. Repite con pantalla apagada, cambios de orientación, letra grande y
   retirada de cada permiso. El bloqueo debe poder detenerse siempre.
   La pérdida del permiso de pantalla puede hacer que Android cierre APU.
   El bloqueo no se reactiva al volver a concederlo. Si algo falla,
   abre Ajustes y retira **Mostrar sobre otras aplicaciones** a APU.

## Contraste y salidas

Anota la configuración inicial para poder restaurarla. Repite la pausa de
Lectura en modo claro y oscuro con tres botones, si el teléfono lo permite.
Comprueba que se distinguen Atrás, Inicio y Recientes al abrir Lectura,
durante la pausa y al salir. Cambia el tema con la sesión activa y vuelve
a Lectura. Prueba también gestos si están disponibles. Con letra al 130 %
y en horizontal, desliza el contenido si hace falta y verifica que puedes
pulsar **Volver al inicio** y **Detener y liberar**. Anota en el registro la
configuración, el resultado y la acción afectada si hubo algún fallo.
Si una opción no está disponible, registra «No aplica». Restaura los ajustes.

## Cierre

Detén la sesión, elimina las reglas de prueba y retira los permisos de uso y
pantalla. Desinstala únicamente las aplicaciones de prueba que instalaste
para este ensayo. Revoca la autorización USB y desactiva la depuración.
No compartas registros del sistema. Las pruebas automatizadas con permisos
temporales pertenecen exclusivamente a emuladores desechables.
