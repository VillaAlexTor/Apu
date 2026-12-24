# Emparejamiento de instalaciones

## Alcance

La API y el panel web permiten iniciar, confirmar y revocar un vínculo.
La [app Android](../../android/README.md) usa entrada manual y Keystore.
La prueba en `dashboard/e2e/installation.ts` simula la instalación con claves
efímeras y datos sintéticos. Registrar la instalación no autoriza la ubicación ni habilita
módulos. Todas las rutas siguientes llevan el prefijo `/api/v1`.

## Desde el panel

La ruta base de una familia es `/tenants/{tenantId}/families/{familyId}`.
La API comprueba la sesión y la pertenencia vigente. El tutor solo accede
a familias asignadas. El propietario y el administrador pueden gestionar
las de su organización. Las escrituras requieren CSRF.

| Método | Sufijo | Resultado |
|---|---|---|
| POST | `/pairing-codes` | Devuelve `id`, `code`, `expiresAt` una sola vez. Sin cuerpo. |
| GET | `/pairing-codes/{pairingId}` | El emisor revisa `pending` sin recuperar el secreto. |
| DELETE | `/pairing-codes/{pairingId}` | El emisor o la administración invalida el código. Sin cuerpo. |
| GET | `/devices` | Lista `items` con dispositivos asociados. |
| POST | `/devices/{deviceId}/revoke` | Solo administración con `currentPassword`. Devuelve 204. |

Hay como máximo un código pendiente por emisor y familia. Emitir otro
reemplaza el anterior. El código vence en cinco minutos. Renombrar la familia,
retirar la asignación,
cambiar el rol del emisor, suspender su cuenta u organización o pausar el plan
invalida los códigos afectados. Restablecer el acceso exige emitir otro código.
Los dispositivos ya vinculados se conservan. El QR se construye
localmente con el mismo texto. Nunca se transmite en la URL. La primera mitad
permite ubicar el registro mediante un hash. El hash completo valida el código.
Tras cinco fallos para el mismo selector se bloquea. La API admite en total
doce emisiones por usuario cada cinco minutos. En esa misma ventana, la vista
previa y la confirmación comparten doce intentos por IP. La consulta de estado
y la desvinculación tienen límites independientes de 120 solicitudes por IP
cada una. Agotar los intentos de código o las consultas de estado no bloquea
la desvinculación. Los [límites se comparten entre réplicas](../limites-compartidos.md).

## Desde la instalación

1. Introducir el código manualmente, sin cámara. Normalizar a mayúsculas y quitar los
   espacios y guiones. Quedan 16 caracteres del alfabeto
   `ABCDEFGHJKLMNPQRSTUVWXYZ23456789`.
2. Enviar `POST /pairing/preview` con `code`. Mostrar `tenantName` y `familyName`,
   el alias que podrán ver y la posibilidad de desvincularse. Indicar que no se
   activará ningún módulo. Ofrecer una salida sin registrar el dispositivo.
3. Tras la aceptación explícita de `pairing-v1`, generar una clave ECDSA P-256
   en Android Keystore. Mantener allí la clave privada. Firmar con
   `SHA256withECDSA` los siguientes campos UTF-8 unidos con LF, sin salto final.

```text
apu-pair-v1
{pairingId}
{código normalizado}
{alias}
{appVersion}
pairing-v1
```

4. Enviar `POST /pairing/confirm` con `code`, `pairingId`, `alias`, `appVersion`,
   `accepted: true`, `consentVersion: "pairing-v1"`, `publicKey` (SPKI DER en
   Base64 estándar) y `signature` (DER en Base64 estándar). El servidor vuelve
   a comprobar los nombres mostrados, el vínculo del tutor, la vigencia del
   código y el cupo. Guarda la fecha de consentimiento en `pairedAt`, el actor
   que emitió el código, la versión aceptada y la clave pública.
5. Conservar el identificador `pairingId` antes de enviar la confirmación.
   Es el `id` de la instalación en la respuesta 201. Si se pierde la respuesta,
   comprobar el estado con ese identificador y la clave ya creada, sin repetir
   la confirmación. El campo `modules` está vacío.
   El código se consume en la misma transacción. Cada instalación tiene una
   clave diferente. Una reinstalación requiere un vínculo nuevo.

## Comprobar o retirar el vínculo

La instalación puede usar `POST /devices/{deviceId}/status` y
`POST /devices/{deviceId}/disconnect` aunque el plan esté suspendido.
En cada solicitud envía `timestamp` en segundos Unix, un `nonce` UUID nuevo y
`signature`, con el mismo formato de firma y esta secuencia de campos.

```text
apu-device-v1
{status o disconnect}
{deviceId}
{timestamp}
{nonce}
```

Los UUID van en minúsculas. El margen de reloj es de cinco minutos. Repetir
un nonce o cambiar la operación invalida la solicitud. La consulta devuelve
solo los datos del propio vínculo. Desvincular devuelve 204, elimina la clave
pública y libera el cupo. El cliente debe borrar su clave local. La plataforma
recibe únicamente el consumo agregado. Los eventos de emparejamiento y de
dispositivos quedan fuera de su vista de auditoría.

Los errores `invalid_pairing_code`, `invalid_consent` y `invalid_device_proof`
no devuelven secretos. Ante `device_limit_reached`, primero se debe liberar
una plaza o ampliar el plan. Ante un código inválido, iniciar una sesión
de emparejamiento nueva. No registrar códigos, claves privadas ni firmas.
