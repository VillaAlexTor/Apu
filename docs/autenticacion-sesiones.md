# Autenticación y sesiones

## Flujo

1. El usuario inicia sesión con email y contraseña.
2. La API valida credenciales y estado de la cuenta.
3. Si el usuario es `platform_admin`, `tenant_owner` o `tenant_admin`, la API
   exige TOTP o un código de recuperación antes de crear la sesión.
4. La API genera un identificador de sesión opaco de alta entropía.
5. PostgreSQL almacena únicamente el hash SHA-256 del identificador.
6. El navegador recibe la sesión en una cookie `HttpOnly`; cada petición vuelve
   a comprobar expiración, revocación y estado del usuario.

Las contraseñas se almacenan con Argon2id. Los identificadores de sesión y
tokens CSRF nunca se almacenan en texto plano ni aparecen en logs. Los tokens
de dispositivos Android son credenciales distintas y no reutilizan la
sesión humana del panel.

## Invitaciones

No existe registro público. Un `platform_admin` crea la organización y asigna
el rol inicial. Para cuentas nuevas, la API genera un token de activación de un
solo uso, almacena únicamente su hash y lo invalida al aceptarlo o al superar
72 horas. El enlace se muestra una sola vez al operador. Puede retirarlo
desde la lista de usuarios, lo que libera la plaza de esa invitación. La
activación y la retirada se excluyen mutuamente. La entrega de invitaciones
por correo queda pendiente.

## Enlaces de un solo uso

Los enlaces nuevos de activación y recuperación transportan el secreto en el
fragmento `#token=…`. El navegador carga `/activar` o `/restablecer` sin enviar
ese fragmento al servidor web. El formulario lo conserva en memoria, limpia
la dirección de la pestaña y envía el secreto a la API al confirmar. Si se
recarga la página antes de confirmar, hay que abrir de nuevo el enlace
original. No se deben compartir enlaces ni incluirlos en capturas o logs.

Los enlaces anteriores con `?token=…` siguen funcionando durante su vigencia.
En esos casos la petición inicial incluye la consulta. Hay que excluirla de
los registros de acceso del servidor web y del proxy. El formulario rechaza
enlaces con varios tokens o con un token mal formado.

## Renovación

La persona abre **Seguridad**, despliega **Sesión actual** y confirma su
contraseña antes del vencimiento. `POST /api/v1/auth/session/renew` requiere
la cookie y el token CSRF vigentes. La operación conserva el identificador
interno de la sesión y su verificación MFA. Rota ambos secretos, devuelve
`expiresAt` y registra `auth.session.renewed` en la misma transacción. Dos
solicitudes con los mismos secretos solo pueden renovar una vez. Las demás
sesiones del usuario mantienen sus fechas.

Cada renovación añade el TTL configurado a la hora actual, con un límite
absoluto de dos TTL desde el inicio de la sesión o siete días, lo que ocurra
antes. Con la configuración local el límite es de 24 horas desde el ingreso.
Si se alcanza el máximo, la API devuelve `409 session_limit`. Al expirar o
revocarse la sesión hay que iniciar sesión de nuevo, incluido MFA si procede.
Una respuesta perdida después de la rotación puede exigir un nuevo ingreso.

## Revocación

Revocar todas las sesiones ante cambio de contraseña, desactivación, sospecha de
compromiso o cambio sensible de rol. Cerrar sesión revoca inmediatamente el
registro correspondiente. La revocación global invalida enlaces de recuperación,
retos MFA, códigos de emparejamiento y verificaciones de contraseña en curso.
Al cambiar el rol se invalidan los códigos que se emitieron con el rol anterior
en esa organización. Guardar el mismo rol conserva las sesiones.

## MFA y recuperación

MFA TOTP es obligatorio para `platform_admin`, `tenant_owner` y `tenant_admin`.
Las cuentas que ya activaron MFA conservan el segundo factor aunque cambien de rol.
El consumo del reto, del paso TOTP o código de recuperación, la creación de
sesión y la auditoría se confirman en una transacción. Un fallo de persistencia
permite reintentar con el mismo reto si todavía es válido.
El secreto TOTP se cifra con AES-256-GCM, cada paso TOTP solo puede utilizarse
una vez y el alta entrega diez códigos de recuperación de un solo uso. Los
retos de autenticación vencen después de cinco minutos y se bloquean al octavo
intento fallido.

La recuperación usa un token aleatorio de un solo uso, almacena únicamente su
hash, vence después de 30 minutos y responde de manera indistinguible exista o
no la cuenta. Al restablecer o cambiar la contraseña se revocan todas las
sesiones. Producción exige SMTP con STARTTLS; el token local solo puede
exponerse cuando `APU_EXPOSE_DEVELOPMENT_TOKENS=true` fuera de producción.

Las contraseñas nuevas requieren al menos 15 caracteres, aceptan frases y
Unicode, y se rechazan si pertenecen a la lista local de valores comunes. No se
fuerzan cambios periódicos sin evidencia de compromiso.

## Controles

- El inicio de sesión admite ocho intentos por IP y por cuenta cada 15
  minutos. Crear una sesión con éxito libera ambos contadores. El segundo
  factor sigue siendo necesario donde corresponda.
- La recuperación admite cinco solicitudes por IP y por cuenta en 15
  minutos. Al alcanzar el límite se conserva la respuesta genérica `202`.
  La activación y la confirmación del restablecimiento tienen contadores
  independientes de ocho intentos por IP cada 15 minutos.
- La confirmación de la contraseña actual comparte un límite de ocho
  intentos por usuario cada 15 minutos entre las operaciones protegidas.
  Una verificación correcta reinicia ese contador.
- El alta y la verificación del segundo factor comparten 120 solicitudes
  por IP en cinco minutos. Confirmar el alta o verificar un código consume
  además uno de ocho intentos por usuario en 15 minutos, incluso si se
  obtiene otro reto. Se conserva el tope de fallos del propio reto.
- PostgreSQL mantiene los [límites compartidos](limites-compartidos.md)
  entre procesos y reinicios. Si no se puede verificar el contador se
  responde `503 limits_unavailable`. Por defecto se usa la IP de la conexión.
- Cada proceso admite cuatro cálculos de contraseña simultáneos. El
  cuerpo de las solicitudes de autenticación se limita a 32 KiB. Si se
  agota la capacidad de cálculo, `503 auth_busy` indica una espera breve.
  Tanto `503` como `429` en estos controles incluyen `Retry-After`.
- Las respuestas de acceso no revelan si una cuenta existe.
- La cookie de sesión usa `HttpOnly`, `Secure` y `SameSite`. En desarrollo
  local se permite HTTP y se elimina el prefijo `__Host-`.
- El token CSRF independiente se comprueba contra el hash de la sesión.
  Se rechazan cookies de sesión duplicadas y cabeceras de origen o CSRF
  ambiguas. El panel solo reenvía a la API la cookie de sesión en sus
  lecturas de servidor y rechaza redirecciones al consultar la API.
- Los cambios de rol, la facturación y las acciones destructivas requieren
  reautenticación.

El TTL y los códigos de error deben quedar sincronizados con
`api/openapi.yaml` y la configuración del entorno. La sesión inicial dura 12
horas y es configurable entre 15 minutos y 7 días.
