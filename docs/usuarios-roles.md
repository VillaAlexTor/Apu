# Usuarios y roles

## Jerarquía

| Nivel | Actor | Alcance |
|---|---|---|
| Operación | `platform_admin` | Todos los tenants, sin datos sensibles por defecto |
| Operación | `support_agent` | Soporte técnico limitado y auditado |
| Cliente | `tenant_owner` | Un tenant; facturación, usuarios y configuración |
| Cliente | `tenant_admin` | Un tenant; usuarios, familias y dispositivos |
| Cliente | `guardian` | Familias y dispositivos asignados |
| Dispositivo | `device` | Su propia identidad y datos de sincronización |

El menor no es una cuenta de acceso al panel. Su conocimiento y consentimiento
se gestionan en el dispositivo y en la configuración de módulos.

## Reglas

- Un usuario puede pertenecer a uno o más tenants, con roles independientes.
- Un tutor solo ve familias explícitamente asignadas dentro de su tenant.
- Los propietarios y administradores del cliente gestionan los nombres y los
  vínculos de las familias de su organización. Las cuentas de plataforma quedan
  excluidas de estas rutas, incluso si también tienen una membresía de cliente.
- `tenant_owner` puede transferir propiedad o cancelar la suscripción.
- `tenant_admin` no puede cambiar facturación ni elevar su propio rol.
- `support_agent` nunca obtiene acceso implícito a coordenadas descifradas.
- Los cambios de rol requieren reautenticación y auditoría.
- El dispositivo no es usuario humano y no puede usar rutas del panel.

## Ciclo de vida del usuario

`invited → active → suspended → deactivated`

Las invitaciones expiran a las 72 horas y son de un solo uso. Una invitación
vigente reserva una plaza e impide generar un segundo enlace para el mismo
correo. Cuando caduca, la plaza queda libre y el operador puede volver a invitar.
En **Usuarios** de `/platform` también puede retirar una invitación pendiente
con su contraseña. La retirada queda auditada, libera el cupo al instante
e impide activar el enlace original. Al volver a invitar se puede corregir el
nombre de la cuenta sin activar. Se conserva el nombre de una cuenta activa
cuando se incorpora a otra organización.
La activación se limita a la organización del enlace. Si la cuenta ya está
activa, el operador puede asignarla a otra organización sin cambiar su contraseña.
Desactivar un usuario revoca sus sesiones, pero no elimina la auditoría histórica.

## Autenticación

Contraseña con Argon2id, MFA para roles administrativos, sesiones de corta
duración y revocación inmediata. El proveedor de pagos no autentica usuarios
de APU: solo comunica eventos verificados.

