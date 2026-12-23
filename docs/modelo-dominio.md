# Modelo de dominio

## Entidades principales

```text
Tenant ──< TenantUser >── User
  ├── Subscription
  └── Family ──< FamilyGuardian >── TenantUser (guardian)
        └──< Device
               ├──< DeviceModule
               ├──< Location
               ├──< Geofence
               ├──< Command
               └──< AuditEntry
```

### Tenant

Cliente aislado del resto del servicio. Contiene usuarios, suscripción, familias
y configuración comercial.

### Subscription

Estado y límites del plan contratado por el tenant.

### User

Identidad de acceso del panel con uno o más roles dentro del tenant.

### Guardian

Usuario con el rol `guardian` en la organización. Usa sus credenciales de
`User`. Cada vínculo `FamilyGuardian` le da acceso a una familia mientras la
cuenta, la organización y la membresía de tutor estén activas.

### Family

Agregado de autorización. Todas las operaciones sobre dispositivos comienzan
resolviendo la familia del actor.

### Device

Representa una instalación Android vinculada. Tiene alias, clave pública,
estado (`pending`, `active`, `revoked`) y última conexión.

### DeviceModule

Estado de una capacidad por dispositivo:
`disabled`, `pending_permission`, `active` o `error`.

### Location

Muestra cifrada con `device_id`, latitud, longitud, precisión, `recorded_at` y
`event_id` único por dispositivo.

### Geofence

Área circular con nombre, centro, radio, estado activo y configuración de
notificaciones.

### UsageReport

Informe voluntario de un día en Bolivia por dispositivo. El total y las
opciones compartidas se cifran juntos. La instalación puede reemplazar o
borrar sus informes. El servidor conserva como máximo siete fechas.

### LimitProposal

Propuesta cifrada de días, minutos y horas, disponible durante 24 horas
para un vínculo. La revisión avanza al reemplazarla o retirarla. La lectura
no cambia la configuración del teléfono. Una regla local incluye la
aplicación elegida o el descanso general y se puede borrar sin conexión.

### Command

Instrucción dirigida a un dispositivo. Estados:
`pending`, `delivered`, `acknowledged`, `expired` y `failed`.

### AuditEntry

Registro de actor, familia, dispositivo, acción, resultado, request ID y hora.
No contiene secretos ni payloads sensibles.

## Reglas de negocio

1. Un dispositivo pertenece a una sola familia y tenant activos.
2. Un código de emparejamiento es de un solo uso y expira.
3. Un dispositivo revocado no puede enviar datos ni recibir comandos.
4. Una muestra repetida por `event_id` es un éxito idempotente.
5. Un módulo desactivado no puede producir nuevas muestras.
6. La retención nunca puede superar el máximo definido por política.
7. El acceso a un recurso requiere pertenencia al tenant y familia del actor.
8. Un comando vencido no se entrega ni se ejecuta.
9. Una capacidad excedente del plan no puede crearse desde la API.

## Estados y transiciones

```text
Device: pending → active → revoked
Module: disabled → pending_permission → active → disabled
Command: pending → delivered → acknowledged
                  ├→ expired
                  └→ failed
```

Las transiciones inválidas deben devolver un error de dominio explícito y no
modificar la base de datos.
