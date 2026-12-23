# APU Dashboard

Frontend web de APU. La primera pantalla es un acceso compartido para tutores, clientes y personal operador; el backend determinará el dashboard y los permisos después de autenticar la sesión.

## Desarrollo

Requiere Node.js 24 y pnpm 10.

```bash
pnpm install
pnpm dev
```

La aplicación queda disponible en [http://localhost:3001](http://localhost:3001).

## Verificación

```bash
pnpm lint
pnpm build
```

El build usa Webpack porque la versión actual de Turbopack presenta un fallo interno al procesar CSS en Windows.

## Integración con el backend

El formulario envía las credenciales a `POST /api/v1/auth/login`, conserva la
sesión mediante cookies seguras y muestra el destino que corresponde al rol.
En desarrollo, `NEXT_PUBLIC_API_BASE_URL` puede apuntar a
`http://localhost:8081/api/v1`.

Las rutas privadas consultan `/auth/me` durante el render del servidor y
redirigen al login o al panel autorizado. La sesión persiste en la cookie opaca
del backend: `platform_admin` recibe `/platform`, `tenant_owner` y
`tenant_admin` reciben `/admin`, y `guardian` recibe `/familia`. Una cuenta sin
un destino autorizado —incluido `support_agent` mientras no exista su panel
limitado— recibe `/acceso-pendiente`. En este corte, la operación completa de
`/platform` está autorizada únicamente para `platform_admin` con MFA verificado.

En **Usuarios** de `/platform` puedes buscar una invitación pendiente por
organización o correo. La fila indica el rol y el vencimiento en hora de La Paz.
**Revocar invitación** pide tu contraseña, inutiliza ese enlace y libera su
plaza. Se puede invitar de nuevo al mismo correo.

`/platform` implementa organizaciones, invitaciones, usuarios, cambios de rol y
estado, revocación de sesiones y auditoría. El cierre de sesión llama a
`POST /auth/logout`, revoca la sesión actual y regresa al acceso compartido.
`/activar` permite que una persona invitada establezca su contraseña.

### Administración de familias

En [`/admin`](http://localhost:3001/admin), los propietarios y administradores
del cliente ven las familias y el directorio de tutores a la vez. Si gestionan
varias organizaciones, el selector solo incluye aquellas donde tienen un rol
administrativo. Al cambiar, se descartan el estado anterior y las consultas en curso.

- `Nueva familia` crea y selecciona la familia. Al reintentar un alta con el
  mismo nombre se reutiliza la clave de la solicitud pendiente.
- `Renombrar` cambia el nombre de la familia seleccionada.
- El directorio muestra los tutores disponibles y los ya asignados, incluidos
  los inactivos que siguen vinculados a la familia. Se puede buscar por nombre
  y filtrar por asignación.
- `Asignar` y `Desvincular` piden confirmación e indican qué tutor y familia
  se verán afectados. Las invitaciones de cuentas se realizan en `/platform`.

Requiere la [API de familias y tutores](../docs/api/README.md#familias-y-tutores)
y la migración `00004_families.sql`. Para comprobar el aislamiento, usa datos
sintéticos, asigna un tutor a dos familias y retíralo de una. Actualiza el
panel y comprueba que la otra conserva su asignación. Una cuenta que solo
tiene el rol `guardian` debe volver a `/familia` al abrir `/admin`.

### Panel del tutor

En [`/familia`](http://localhost:3001/familia) cada tutor consulta las familias
que le ha asignado la administración. La primera aparece seleccionada. La búsqueda
por nombre admite mayúsculas y nombres sin tildes. La ficha muestra la organización,
el rol y las fechas de creación y actualización de la familia. Desde la ficha se puede iniciar el
emparejamiento de una instalación.

Los datos de familia se consultan mediante `GET` en la
[API de familias](../docs/api/README.md#familias-y-tutores). Cada selección
consulta el detalle autorizado. El panel actualiza la lista al pulsar
`Actualizar` y al volver a la pestaña. Si una familia deja de estar disponible,
se retira de la vista. Los errores de conexión permiten reintentar.

Cuando una cuenta administra una organización y es tutora en otra, conserva
`/admin` como destino inicial. Los enlaces `Mis familias` y `Administración`
permiten cambiar de panel. Cada selector se limita a las organizaciones del
rol correspondiente. El cambio de panel vuelve a consultar la sesión.

Para verificar el flujo con datos sintéticos, abre una sesión de tutor y otra de
administrador en perfiles de navegador distintos. Vincula dos familias, filtra
por nombre y cambia la selección. Retira un vínculo desde `/admin` y vuelve a
`/familia`. Comprueba que solo queda la familia autorizada y que al retirar el
último vínculo aparece el mensaje de lista vacía.

### Seguridad de la cuenta

`/recuperar` y `/restablecer` implementan recuperación con respuesta uniforme;
`/seguridad` permite cambiar la contraseña y revoca todas las sesiones. Después
de validar la contraseña, `/mfa` obliga a `platform_admin`, `tenant_owner` y
`tenant_admin` a registrar o verificar TOTP antes de crear la sesión.

### Planes y suscripciones

En `/platform` entra en **Planes**, busca la organización y comprueba sus cupos.
**Elegir** cambia el plan tras confirmar la contraseña. **Sin cupo** indica
que los usuarios o las familias no cabrían en ese plan. **Pausar acceso**
restringe la organización sin ampliar la vigencia. **Reanudar acceso** retira
la pausa. Cada cambio aparece en la actividad reciente.

**Simular pago** está disponible en Compose local. Elige el resultado, el
importe de prueba en centavos y la moneda. La aprobación cambia la vigencia,
el fallo inicia la gestión de impago y ninguna opción genera cobros reales.
El importe inicial de 100 centavos es solo un ejemplo para la simulación.

En `/admin`, abre **Ver plan** para consultar el consumo y las fechas. Solo el
propietario puede elegir **Cancelar renovación**. Si se alcanza el cupo de
familias, el botón de alta se deshabilita. Durante una pausa sigue siendo
posible desvincular tutores.

### Dispositivos

En la ficha de una familia, **Generar código** muestra el QR y una alternativa
de texto durante cinco minutos. **Invalidar código** lo cancela. Si se vuelve a
la pestaña del tutor antes de vencer, el panel verifica la asignación y el
estado antes de recuperar el código en memoria. Una recarga completa descarta
el código local. Puedes generar otro para invalidar el anterior.

La instalación necesita confirmar la familia y firmar la solicitud.
[Contrato de emparejamiento](../docs/api/emparejamiento.md). El panel actualiza
la lista cuando el código deja de estar pendiente. En `/admin` puedes
desvincular cada dispositivo tras confirmar tu contraseña.

### Límites y horarios

En **Dispositivos** de `/admin` y `/familia`, elige los días, un presupuesto
diario y, si procede, un descanso. El gráfico muestra la semana en Bolivia.
El [código de horario](../docs/api/limites-horarios.md) se puede copiar o
enviar a un teléfono durante 24 horas. Se puede reemplazar o retirar.
La aplicación se elige en Android y los avisos requieren activación local.

### Tiempo de uso

Con la [API local configurada](../docs/api/tiempo-de-uso.md), abre una
familia en `/admin` o `/familia`. Selecciona **Tiempo de uso** junto al
teléfono de prueba. El total de la semana incluye solo las fechas compartidas
durante los últimos siete días en Bolivia. Un día sin informe queda vacío.
Los minutos parciales, las aplicaciones y el estado puntual se muestran
según los datos compartidos por la persona que usa el teléfono.

Elige otro equipo para comprobar que los informes se mantienen separados.
En la app de depuración, pulsa **Borrar mis informes** y confirma.
Con el canal en directo activo el panel vuelve a consultar el historial.
Al ocultar la pestaña o perder la conexión detectada por el navegador,
el panel cierra el informe. Para verlo de nuevo hay que abrirlo y obtener
una lectura autorizada del servidor.

### Prueba de extremo a extremo

Desde `dashboard/`, con las dependencias instaladas y Docker en marcha,
puedes comprobar las imágenes de producción en un entorno local aislado.

```bash
pnpm exec playwright install chromium
pnpm test:compose
```

Si ya tienes Edge, en PowerShell puedes usar
`$env:APU_E2E_BROWSER = "msedge"` en lugar de instalar Chromium.
Deja libres los puertos locales 13107, 18187 y 15437. El comando crea un
proyecto Compose con nombre aleatorio, una base vacía y un operador temporal.
Al terminar elimina los contenedores, la red, las imágenes locales y el
volumen de ese proyecto. Conserva los datos del entorno habitual.

Para revisar solo la zona del mapa con datos sintéticos, establece
`APU_E2E_MAP_PREVIEW=1` antes de `pnpm test:compose`. El recorrido genera
`backend/tmp/apu-mapa-360.png` y `backend/tmp/apu-mapa-1280.png`. La opción
está desactivada por defecto y solo se usa en el proyecto temporal.

La prueba recorre los tres paneles. Retira y vuelve a emitir una invitación,
inscribe MFA para operador y propietario y asigna un tutor a una familia.
Vincula y revoca una instalación simulada, cambia de plan, pausa y reanuda
el acceso, comprueba el historial de pruebas de pago y cancela la renovación.
También cambia el rol del tutor y comprueba el cierre de su sesión. En el
proyecto Compose se verifica además la recuperación de contraseña mediante
el enlace local de prueba, el modo de consulta del mantenimiento y la
[restauración de PostgreSQL](../docs/backup-recuperacion.md#pruebas).

### Prueba en integración continua

GitHub Actions genera los tipos de rutas antes de invocar TypeScript.
Compila con `NEXT_PUBLIC_API_BASE_URL=http://127.0.0.1:8181/api/v1` y copia
`public` y `.next/static` al paquete autónomo, igual que el Dockerfile.
`APU_E2E_STANDALONE=true` hace que Playwright levante ese servidor en el
puerto 3101. Las tres sesiones del recorrido usan el mismo paquete compilado.

### Prueba con servidor de desarrollo

El flujo `pnpm test:e2e` usa Playwright y necesita una API aislada en
`http://127.0.0.1:8181`, con `APU_ENV=test`, `APU_BILLING_SIMULATOR=true` y
`APU_ALLOWED_ORIGIN=http://127.0.0.1:3101`. Define además una clave efímera
`APU_FIELD_ENCRYPTION_KEY` en la API para probar el mapa y las zonas.
`pnpm test:compose` ya la genera automáticamente. Usa una base desechable. La prueba
crea organizaciones, usuarios, una familia y un vínculo simulado. No la ejecutes
contra servicios compartidos.

1. Crea un operador nuevo con `cmd/apu-admin`, correo `e2e-<uuid>@example.invalid`
   y contraseña aleatoria de 15 caracteres o más. La prueba inscribe MFA una
   sola vez. Usa una cuenta nueva en cada ejecución.
2. En el entorno de la prueba configura `APU_E2E_EMAIL` y `APU_E2E_PASSWORD`
   con las mismas credenciales. No las guardes en el repositorio.
3. Ejecuta `pnpm exec playwright install chromium` o selecciona Edge ya instalado
   con `APU_E2E_BROWSER=msedge`. Ejecuta `pnpm test:e2e` desde `dashboard/`.
   Playwright inicia y detiene el servidor de Next en el puerto 3101.

El flujo también está definido en [GitHub Actions](../.github/workflows/quality.yml).
No requiere una cuenta de pagos ni un dispositivo físico.
