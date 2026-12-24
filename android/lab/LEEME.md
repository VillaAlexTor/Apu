# APU Familia en un teléfono de laboratorio

Este paquete contiene una compilación de depuración para la API local,
un diagnóstico USB de solo lectura y una hoja de resultados. Todo el
recorrido se limita a un teléfono de pruebas con actividad ficticia.
La app necesita Android 8 o posterior. El informe de uso necesita Android 9.
No incluyas datos personales, identificadores de equipos ni registros del
sistema en la hoja. Conserva una copia separada por dispositivo.

## Antes de instalar

1. Prepara el servidor de APU en el equipo de pruebas y una familia sin datos
   reales. Comprueba que la API local responde en el puerto 8081 y que está
   configurada la clave de cifrado de campos. El paquete no incluye el
   servidor, claves, credenciales ni licencias de distribución.
2. Usa PowerShell 7.2 o posterior con [ADB](https://developer.android.com/tools/adb)
   en el PATH. Conecta un único teléfono de laboratorio. Autoriza el equipo
   desde el teléfono. Extrae el ZIP y abre PowerShell en esa carpeta.
3. Comprueba la huella del APK respecto de la obtenida al compilar y ejecuta
   el diagnóstico. Continúa únicamente si aparece `UsbConnected`.

```powershell
Get-FileHash ./apu-familia-debug.apk -Algorithm SHA256
./Test-ApuPhone.ps1
```

## Conexión por cable

Usa una instalación nueva. Si ya hay una versión anterior, comprueba el
vínculo y sus datos antes de decidir si la sustituyes. Estos comandos no
reemplazan un reenvío de puerto existente.

```powershell
adb -d install ./apu-familia-debug.apk
adb -d reverse --no-rebind tcp:8081 tcp:8081
./Test-ApuPhone.ps1 -Inspect -ApkPath ./apu-familia-debug.apk
```

Comprueba `InstalledApk = Match` y anota la versión. `Unknown`, `Unreadable`
o `NotChecked` dejan la comprobación pendiente. El diagnóstico no concede
permisos. Registra los permisos que pruebes, sin copiar la salida de ADB.

## Prueba funcional

1. Genera el código en la ficha de la familia en `/admin` o `/familia`.
   Escribe los 16 caracteres, comprueba a quién llegarán los informes y
   acepta únicamente el vínculo de laboratorio. Reabre la aplicación.
2. Abre **Tiempo de uso** con la ubicación apagada. Comprueba el estado
   sin acceso especial y después concede acceso en Ajustes. Alterna
   pantalla encendida y apagada. Con actividad sintética suficiente,
   comprueba el tiempo de hoy, la meta local y la vista de ayer.
3. Descarta la vista previa y comprueba en el panel que no hay informe
   nuevo. Comparte el total. Repite con los detalles opcionales. Debe
   quedar una sola entrada de hoy. Comprueba en el panel la diferencia
   entre días sin informe, cero minutos e intervalos parciales.
4. Retira el acceso especial. Prueba cancelar el borrado y luego confírmalo.
   Comprueba en el panel que desaparecen los informes. Perder el permiso
   de Android por sí solo no borra lo que ya se compartió.
5. Prueba ubicación únicamente con una fuente de posiciones sintéticas
   verificada. De lo contrario deja esos casos pendientes. Confirma
   primero el rechazo y después la notificación visible. Retira el
   reenvío durante la prueba de corte y restablécelo con la misma orden
   de conexión. Comprueba la retirada tras pulsar **Detener**.

## Límites en Android 9 o posterior

1. En **Tiempo de uso → Límites y horarios** prueba un descanso general sin
   permiso de uso. Elige un intervalo cercano y activa las notificaciones.
   Detén la sesión desde la notificación. Verifica también el paso de un día
   seleccionado a otro sin seleccionar en hora de Bolivia, sin mover el reloj.
2. En el panel prepara una propuesta de un minuto y envíala al vínculo de
   laboratorio. Elige una aplicación sin datos personales en el teléfono.
   Consulta la propuesta, cancela y comprueba que no se ha guardado. Repite
   con el código manual, guarda y verifica que no se ha compartido un informe.
3. Con permiso de uso, activa los avisos y usa esa aplicación. Compara el
   tiempo con un cronómetro. Debe aparecer un recordatorio y la aplicación
   debe seguir utilizable. Añade un horario distinto para el fin de semana
   y comprueba que importar días ya asignados exige resolver la coincidencia.
   Pausa, reanuda y retira el permiso de uso durante
   una sesión. Confirma que la sesión termina. Elimina las reglas de prueba.

El kit para teléfonos físicos contiene la variante de avisos. Las pruebas de
suspensión de aplicaciones usan un emulador administrado desechable y una
compilación distinta. Mantén el teléfono fuera de esas pruebas.

## Registro y cierre

Completa `registro.csv` con resultados agregados. Marca cada caso como
aprobado, fallido, pendiente o no aplicable. El porcentaje de batería leído
por APU no mide su consumo. Para medirlo hacen falta intervalos comparables
sin carga USB y otra compilación que apunte a un laboratorio HTTPS.
En el repositorio, `docs/pruebas-ubicacion-android.md` detalla el protocolo.

Detén la ubicación y confirma la retirada en el panel antes de desvincular.
Borra los informes restantes, retira el acceso especial y desvincula la app.
Si creaste el reenvío por USB, retíralo con la siguiente orden. Desactiva la
depuración USB del equipo de laboratorio al terminar.

```powershell
adb -d reverse --remove tcp:8081
```
