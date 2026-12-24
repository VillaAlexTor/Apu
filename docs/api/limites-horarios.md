# Límites de uso por aplicación y horarios

## Qué puede decidir cada persona

En APU Familia 0.6.0 de depuración (Android 9 o posterior), abre **Tiempo de
uso → Límites y horarios**. Elige una aplicación del perfil actual o **Añadir
descanso general**. Se pueden guardar hasta 32 reglas entre todas las
aplicaciones y los descansos generales. Se pueden editar, pausar,
reanudar y eliminar sin red. Al editar una regla en pausa se conserva su estado.

Para fijar 45 minutos de lunes a viernes y 90 el fin de semana, guarda
primero los 45 minutos con sábado y domingo desmarcados. Pulsa **Añadir otro
horario** en esa misma aplicación. El editor propone los dos días libres.
Escribe 90 y guarda. Si ya asignaste los siete días, quita días de una regla
antes de añadir la siguiente. Las reglas en pausa reservan sus días para
poder reanudarlas sin crear dos límites el mismo día.

Los días se asignan por aplicación. El descanso general tiene su propio
calendario. Si importas un código que repite días reservados, debes quitar
la coincidencia antes de poder guardar. **Usar los días libres** selecciona
todos los días aún disponibles en el editor. Comprueba la selección.

- Un presupuesto admite de 1 a 1440 minutos por día. Vuelve a cero a medianoche
  en `America/La_Paz`. Se compara con el uso estimado desde el inicio del día,
  aunque la regla se haya creado más tarde.
- El descanso puede combinarse con el presupuesto o usarse solo. La hora de
  inicio está incluida y la de fin queda fuera. Deben ser distintas. Si el
  viernes está seleccionado, un descanso de 22:00 a 06:00 continúa el sábado
  hasta las 06:00, incluso con el sábado desmarcado.
- El descanso general solo usa el reloj. Un límite con minutos activos requiere
  el acceso especial de uso de Android. Un intervalo por aplicación recuerda
  la hora de descanso aunque esa aplicación esté cerrada.
- **Activar avisos** inicia una sesión local con notificación visible. Se puede
  detener desde la notificación o la app. Cambiar reglas interrumpe la sesión
  para que se pueda revisar la nueva selección. La aplicación no se reactiva
  al arrancar el equipo. Cerrar la tarea o perder un permiso necesario puede
  terminar la sesión.

En [APU Personal](../android-bloqueo-personal.md) también puedes entrar por
**Usar límites sin vincular**. Para mostrar una pausa sobre las aplicaciones
elegidas, revisa los permisos de uso y pantalla, pulsa **Elegir qué bloquear**
y confirma la sesión. La aplicación puede seguir reproduciendo audio y
enviando notificaciones. El temporizador de [Bienestar digital](https://support.google.com/android/answer/9346420?hl=es)
se configura por separado si el teléfono lo ofrece.

En el [laboratorio administrado](../android-bloqueo-administrado.md), pulsa
**Elegir qué bloquear** y confirma la selección local. Android suspende
cada aplicación elegida mientras dure su descanso o el descanso general, o
cuando agote sus minutos del día. Si coinciden varios motivos, la aplicación
se libera al terminar el último. **Detener y liberar** finaliza la sesión.
Ni recibir una propuesta ni guardarla inicia un bloqueo.

## Preparar una propuesta familiar

En `/admin` o `/familia` selecciona la familia, abre **Dispositivos → Límites y
horarios** y revisa la semana. Las franjas coloreadas señalan el descanso.
Puedes copiar el código y dictarlo sin identificar un teléfono. También puedes
elegir un vínculo disponible y **Enviar propuesta**. Solo hay una por teléfono.
Reemplazarla o retirarla modifica lo que se podrá consultar en el futuro.

En el teléfono elige el destino y pulsa **Usar código de horario**. Escribe el
código o pulsa **Consultar propuesta familiar**. Revisa los valores y pulsa
**Guardar en este teléfono**. La consulta es explícita y no transmite la
aplicación elegida, el uso, la aceptación ni el resultado. Una propuesta
con minutos requiere elegir una aplicación. Puede cambiarse antes de guardarla.

El servidor ofrece la propuesta por 24 horas. Un código ya copiado o leído
puede volver a escribirse tras el vencimiento. Una regla local sigue vigente
hasta que se pause, elimine o se limpie el vínculo local. Borrar los informes
diarios deja las reglas y las propuestas intactas.

## Cálculo y permisos del teléfono

`LimitReader` consulta eventos con la pantalla de límites abierta o durante
una sesión visible. Si hay presupuestos activos, reconstruye el estado desde
las 24 horas previas a medianoche y después solicita solo el tramo nuevo.
Cuenta únicamente la parte del día actual con pantalla interactiva y una
actividad en primer plano del paquete elegido. El bloqueo, reinicio, pantalla
dividida y eventos incompletos afectan a la estimación. Si Android omite el
evento inicial de pantalla, una reanudación puede iniciar un tramo marcado
como parcial. Un valor desconocido no equivale a cero.

La sesión comprueba el estado aproximadamente cada 15 segundos con la pantalla
encendida. Al apagarse deja de leer eventos y espera al menos 30 segundos sin
adquirir un bloqueo de suspensión. No garantiza entrega a una hora exacta.
Durante cada sesión se evita repetir el aviso por fecha, aplicación y tipo.
La notificación oculta su contenido en la pantalla bloqueada. Para publicar
avisos hacen falta las notificaciones y los dos canales habilitados.

Los contadores viven en memoria. Las reglas incluyen identificadores de
paquete en un archivo privado excluido de copias de Android. No se sincroniza
el catálogo de aplicaciones. El [informe manual](tiempo-de-uso.md) tiene una
vista previa independiente y su propio consentimiento. La variante de
distribución excluye el servicio de avisos y las declaraciones de acceso de
uso y consulta de lanzadores. La [revisión del servicio visible de uso especial](https://developer.android.com/develop/background-work/services/fgs/service-types#special-use)
y las [pruebas físicas](../pruebas-ubicacion-android.md) siguen pendientes.

## Contrato de la API 0.12.0

Requiere la migración `00014`, la clave de campos y el mismo entorno de
laboratorio que los informes. Todas las rutas llevan el prefijo `/api/v1`.
El recurso del panel es
`/tenants/{tenantId}/families/{familyId}/devices/{deviceId}/usage/proposal`.

| Acción | Solicitud | Resultado |
|---|---|---|
| Consultar | `GET` al recurso del panel con sesión | `{"revision":1}` si nunca hubo propuesta. |
| Crear o reemplazar | `POST` con sesión, CSRF y `{"revision":1,"code":"UYR-JK8-Y8U"}` | Avanza la revisión y devuelve `code` y `expiresAt`. |
| Retirar | `DELETE` al recurso seguido de `/{revision}` con sesión y CSRF | Avanza la revisión y devuelve solo esta. |
| Consultar desde Android | `POST /devices/{deviceId}/usage/proposal` con `DeviceProof` | Devuelve la revisión y, si sigue disponible, el código y el vencimiento UTC. |

La prueba usa la clave del vínculo y las líneas `apu-device-v1`, `usage-v1`,
`proposal`, UUID del teléfono, segundos Unix y nonce UUID, separadas por LF sin
salto final. El servidor descarta firmas repetidas o de otra operación.
La revisión inicial es 1 e independiente de la de informes. Un conflicto
devuelve 409 y requiere volver a leer. Formato no válido da 400, falta de
autenticación 401, acceso denegado 403, vínculo fuera del ámbito familiar
404 y exceso de solicitudes 429. Ninguna respuesta debe almacenarse en caché.

Se comprueban pertenencia, rol, familia, vínculo y plan. Para escribir hace
falta un plan con escritura. La retirada sigue permitida por la API durante
una pausa. Se vuelve a validar al autor antes de entregar el código. Quitar y
reasignar al tutor invalida la propuesta anterior. La desvinculación elimina
la fila. `apu-maintenance` purga vencidas, que ya no se entregan desde su
caducidad. Las copias restauradas requieren reconciliar las bajas posteriores.

La tabla `limit_proposals` conserva identificadores, rol, fechas y un código
cifrado con AES-GCM. Se autentican el dominio, organización, familia, teléfono,
revisión, autor y rol. La auditoría registra `usage.proposed`,
`usage.proposal_read`, `usage.proposal_reviewed` y `usage.proposal_withdrawn`
sin códigos ni nombres de aplicaciones. El operador de plataforma no tiene
acceso al contenido.

## Código de horario

Es un formato público para evitar errores al copiar. No autentica personas
ni concede acceso a una cuenta. El panel y el servidor usan tres grupos de
tres símbolos. Android admite también minúsculas, espacios o guiones omitidos.

1. Usa bits 0 a 6 para lunes a domingo. Debe elegirse al menos uno.
2. Usa cero para minutos ausentes. Para el descanso usa minutos desde las
   00:00 más uno en cada extremo, o ambos a cero si no hay descanso.
3. Codifica `2^39 + ((días × 1441 + minutos) × 1441 + inicio) × 1441 + fin`
   en ocho dígitos, de mayor a menor peso, con el alfabeto
   `ABCDEFGHJKLMNPQRSTUVWXYZ23456789`.
4. Partiendo de cero, calcula `(3 × acumulado + dígito) mod 32` para cada
   dígito. Añade el símbolo del resultado como noveno carácter.

| Código | Significado en Bolivia |
|---|---|
| `UYR-JK8-Y8U` | Lunes a viernes, 45 minutos y descanso de 22:00 a 06:00. |
| `5B7-JEA-GTA` | Todos los días, descanso de 22:00 a 06:00. |
| `5B9-BY9-K7B` | Todos los días, 30 minutos sin descanso programado. |
