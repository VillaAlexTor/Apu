# Flujos funcionales

## 1. Alta administrativa y primer acceso

1. Un administrador autorizado crea o invita al usuario; no existe registro público.
2. El usuario envía email y contraseña en el login compartido.
3. El backend normaliza el email y verifica la contraseña con Argon2id.
4. Se emite una sesión opaca de duración limitada y se guarda únicamente su hash.
5. El backend resuelve el rol y el panel muestra el dashboard correspondiente.

Errores: credenciales inválidas, cuenta inactiva o rate limit.

## 2. Emparejamiento

1. El tutor asignado o la administración del cliente solicita un código.
2. El backend guarda el hash, expiración e intentos permitidos.
3. El panel muestra texto y QR.
4. La persona escribe o pega el código en Android, sin usar la cámara.
5. Comprueba la organización y la familia, elige un alias y acepta el vínculo.
6. Android genera la clave en Keystore y conserva el identificador local.
7. Android confirma con código, clave pública, firma y versión de aplicación.
8. El backend valida y crea la instalación con todos los módulos desactivados.
9. El código se invalida y se audita el resultado.

Un código expirado, usado previamente o excedido en intentos no puede vincular
un dispositivo.

## 3. Activación de ubicación

1. El tutor asignado o la administración del cliente solicita la ubicación.
2. En el teléfono, **Comprobar vínculo** muestra los destinatarios y la retención.
3. La persona puede rechazar la solicitud o aceptar, con zonas opcionales.
4. Android exige el permiso de ubicación y notificaciones visibles. Si se
   deniegan, la solicitud sigue pendiente y no se inicia la captura.
5. La app firma la decisión, verifica el estado e inicia un servicio visible.
6. **Detener** interrumpe la captura y solicita el cierre del permiso. Al
   confirmarse, el panel pierde el historial y se eliminan zonas y avisos.

## 4. Sincronización

1. El recolector crea una muestra con `event_id`.
2. Room la guarda en la cola cifrada.
3. WorkManager revalida la autorización y procesa los lotes pendientes.
4. El cliente envía el lote con `Idempotency-Key`.
5. El backend autentica, verifica firma, valida rangos y persiste.
6. Las muestras aceptadas se eliminan de la cola local.
7. El mismo lote se confirma una vez. Si cambia el contenido, se rechaza.
8. Los errores transitorios se reintentan con esperas crecientes. Tras una
   hora sin poder verificar el permiso, se detiene la captura.

## 5. Consulta del historial

1. El panel solicita una página acotada del [historial](api/ubicacion.md).
2. El backend resuelve la familia y verifica rol, dispositivo, plan y permiso.
3. Descifra solo los campos necesarios dentro del plazo permitido.
4. Registra la lectura en auditoría antes de devolver la página con su cursor.
5. Un aviso WebSocket indica que hay cambios. La nueva consulta repite las
   comprobaciones de acceso. La primera página incluye zonas y avisos vigentes.

## 6. Revocación

1. La administración confirma la desvinculación o el teléfono la solicita.
2. El backend invalida la clave pública, cierra el permiso y elimina las zonas.
3. Android comprueba el vínculo en la próxima sincronización. Una revocación
   en el panel no supone que el teléfono desconectado reciba un aviso inmediato.
4. La app detiene la captura y limpia la cola. El historial ya no se puede leer.
5. El mantenimiento elimina las muestras según su retención.

## 7. Recuperación ante fallos

- Sin red: conservar una cola limitada y mostrar estado pendiente.
- Token expirado: renovar una vez; si falla, solicitar login.
- Servidor no disponible: backoff y no borrar datos pendientes.
- Payload inválido: marcar el evento y no reintentarlo indefinidamente.
- Clave perdida: exigir nuevo emparejamiento.

