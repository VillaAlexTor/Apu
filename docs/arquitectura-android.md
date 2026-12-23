# Arquitectura Android

## Responsabilidad

La [app Android](../android/README.md) vincula el teléfono por código, muestra
quién recibirá los datos de instalación y permite finalizar el vínculo.
Solo usa rutas de instalación. La app no accede a la sesión del panel.
La ubicación tiene un [permiso separado](api/ubicacion.md) y la vinculación
manual no requiere cámara.

## Capas

```text
PairingScreen -> PairingViewModel -> PairingRepository -> PairingApi (Retrofit)
                                                      -> PhoneInstallation (Keystore)
```

- Compose muestra entrada de código, revisión, vínculo activo o estado sin verificar.
- El modelo conserva los datos transitorios en memoria, impide envíos duplicados
  y descarta la aceptación al volver al paso de código.
- El repositorio serializa operaciones, valida respuestas y construye las
  solicitudes del [contrato](api/emparejamiento.md).
- Hilt conecta las dependencias. La app no usa almacenamiento de contraseñas.

## Identidad y emparejamiento

La clave privada se genera y permanece en Android Keystore. El backend recibe
solo la clave pública y las firmas. Antes de enviar la confirmación, la app
conserva el UUID de instalación fuera de las copias de seguridad. Si la
respuesta se pierde, consulta el estado con una firma nueva. Si falla la red
durante la desvinculación, conserva la clave para reintentar. Al recibir
`204`, elimina la clave y el UUID. Si el servidor ya retiró el vínculo, se
puede olvidar la instalación local después de comprobar la hora del dispositivo.

## Recolección y sincronización

`LocationControls` presenta destinatarios, duración y la opción de zonas
sin marcar. `Sharing` comprueba de nuevo el vínculo antes y después de
firmar la autorización. `SharingService` usa un servicio de primer plano
de tipo ubicación con una notificación visible que permite detenerlo.
No hay reanudación automática de la captura tras un reinicio.

Cada evento incluye `event_id`, hora UTC, posición y precisión. La cola
Room conserva un lote cifrado por muestra con un máximo de 120. `SyncWorker`
revalida el permiso y utiliza los mismos bytes y el mismo identificador en
cada reintento, con una firma nueva. Se descartan lotes de una hora o más.
`WithdrawalWorker` elimina la clave y los registros del permiso y reintenta
la retirada firmada. `Sharing.recover` termina las retiradas interrumpidas.

## Tiempo de uso

La compilación de laboratorio en Android 9 o posterior ofrece una vista
previa explícita mediante `UsageScreen`. `UsageReader` consulta el acceso
especial del perfil y lee los eventos locales al pulsar el botón.
`ScreenSummary` calcula un día de Bolivia en memoria, con desglose opcional
por etiquetas. Los eventos individuales no entran en Room ni en la API.
Al salir de la pantalla se descartan la vista previa y las selecciones de
aplicaciones, batería y conexión.

`DailyGoals` guarda una meta voluntaria por vínculo en un archivo excluido
de las copias de seguridad. Se limpia al olvidar la instalación.
`UsageProtocol` firma el informe revisado o la solicitud de borrado con
la clave del vínculo y su revisión actual. No se programa una tarea
periódica de lectura o reenvío. Los informes se consultan en el panel
desde el [historial de siete fechas](api/tiempo-de-uso.md).

## Límites y horarios

`LimitStore` guarda hasta 32 reglas con `AtomicFile` en el directorio
privado sin copias. Admite el archivo original con una regla por aplicación.
El formato 2 admite reglas por días distintos para un mismo destino. Las
ediciones comprueban la regla previa y la disponibilidad de los días antes
de sustituir el archivo. `RuleCode` valida el
código introducido o recibido tras una consulta firmada. `LimitCounter`
acumula el día actual por paquete seleccionado en memoria. Solo se usa
con presupuestos activos y permiso de uso. `LimitService` funciona durante
una sesión de avisos iniciada en la app, con una notificación para detenerla.
Se excluye del manifiesto de distribución. No hay reinicio automático.
Consulta el [flujo y los límites de precisión](api/limites-horarios.md).

## Privacidad y estados

No iniciar un recolector con el módulo desactivado o el permiso ausente. Mostrar
qué se recolecta y durante cuánto tiempo. Al desvincular, revocar credenciales,
detener workers y borrar la cola local.

## Pruebas de los módulos futuros

Cubrir permisos denegados, pérdida de red, reinicio, batería baja, lotes
duplicados, firma inválida, revocación y migraciones de Room. Usar emuladores o
dispositivos propios con datos sintéticos.
