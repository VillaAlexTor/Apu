# Validación del balanceador de APU

El ensayo en Docker crea y detiene servicios desechables. La herramienta
`apu-verify` solo hace lecturas de un origen HTTPS autorizado. Para aceptar
un despliegue también se necesita evidencia del proveedor.

## Ensayo de fallos en Docker

Desde la raíz, con PowerShell 7.2 o posterior, Docker local en modo Linux
y Compose v2, ejecutar el mismo comando que el trabajo `edge` de CI.

```powershell
pwsh -NoProfile -File ./infra/edge/validate.ps1
```

La compilación descarga imágenes y dependencias. El [proyecto temporal](../infra/edge/lab.yaml)
usa un nombre aleatorio, redes internas y volúmenes propios, sin publicar
puertos. El emisor sin red genera una CA privada de laboratorio, certificados
de diez días y credenciales aleatorias. La CA se queda en el laboratorio.
El cliente recibe el certificado público de confianza y el archivo de sesión
sintética. Carece de acceso directo a la base de datos.

El [guion](../infra/edge/validate.ps1) comprueba lo siguiente.

1. Un proceso `apu-migrate` prepara la base vacía y termina. Las dos API
   arrancan en modo `production` con una [cuenta separada](despliegue.md#migraciones)
   sin acceso a la credencial del propietario.
   PostgreSQL permite conexiones de red al rol de aplicación por TLS y
   autenticación SCRAM. Se comprueban la migración 16, los dos receptores
   de notificaciones y el cifrado de sus conexiones.
2. HAProxy sirve el panel y la API bajo `https://apu.test:8443`. Se comparan
   los identificadores `X-Request-ID` de seis lecturas de una sesión con los
   registros de ambas API. Se verifica el HTML de `/familia` y la apertura
   de WSS.
3. Se comprueban el host, el origen, la protección de las rutas internas,
   las cookies, CSRF y la aplicación de un límite compartido al variar
   las cabeceras de IP. Desde la red del panel, otro cliente conserva su
   cupo. Las solicitudes de prueba no contienen códigos.
4. Un tutor recibe un aviso de la otra réplica después del primer intervalo
   de latido. La revocación cierra la conexión y bloquea la lectura. Se
   restituye el permiso sintético y se comprueba el cierre de sesión.
5. Se detiene cada API por turno y se comprueba el servicio tras su retirada.
   Con ambas detenidas se exige `503` con `Retry-After` y una portada disponible.
   Al reiniciar, ambas deben atender de nuevo solicitudes de la misma sesión.
6. Solo en la base efímera se retira temporalmente el permiso de actualizar
   `attempt_windows`. Los dos procesos deben seguir respondiendo en `/healthz`
   mientras el balanceador los excluye por `/readyz`. Al restablecer el permiso
   se comprueba la recuperación sin reiniciar los procesos.
7. Se concede permiso de edición sobre una única columna de auditoría en
   la base temporal. El balanceador debe retirar ambas API y devolver `503`.
   Tras corregir los permisos se exige de nuevo el reparto de consultas.

El bloque `finally` retira el proyecto, sus volúmenes y las imágenes locales
del ensayo. Si se interrumpe el proceso desde fuera, identificar primero
el nombre `apuedge-…` que imprimió y confirmar que pertenece a esa ejecución.
Usar `docker compose -p <nombre> -f infra/edge/lab.yaml --profile checks down --volumes --rmi local`
solo para ese proyecto.

## Decisiones de red

- El [HAProxy del ensayo](../infra/edge/haproxy.cfg) termina TLS, exige SNI
  y comprueba el host exacto. Es el primer salto de confianza. Sustituye
  `X-Forwarded-For` por la IP de la conexión y elimina cabeceras alternativas.
  La API confía únicamente en la dirección privada del proxy. Con un CDN
  delante se debe revisar la [cadena de proxies de confianza](https://developer.mozilla.org/en-US/docs/Web/HTTP/Reference/Headers/X-Forwarded-For)
  y restringir el acceso al origen.
- El balanceo es rotativo y sin afinidad. Los [controles de salud](https://www.haproxy.com/documentation/haproxy-configuration-tutorials/reliability/health-checks/)
  consultan `/readyz` cada dos segundos. Dos fallos retiran una réplica y
  dos aciertos la reincorporan. Las réplicas parten fuera de servicio.
  El ensayo espera hasta 40 segundos a que HAProxy confirme el estado
  esperado por su interfaz local `127.0.0.1:8404` dentro del contenedor.
  Ese puerto no se publica. Puede haber peticiones en curso o conexiones
  interrumpidas durante ese intervalo.
- El [tiempo de inactividad de los túneles](https://www.haproxy.com/documentation/haproxy-configuration-tutorials/protocol-support/websocket/)
  es de dos minutos para los latidos de 25 segundos. Se deshabilitaron los
  reintentos del proxy y la caché de respuestas privadas y errores. Véase
  el [manual de HAProxy 3.2](https://docs.haproxy.org/3.2/configuration.html).
- El tráfico del proxy al panel y las API usa HTTP en redes privadas del
  mismo motor. PostgreSQL usa [`verify-full`](https://www.postgresql.org/docs/18/libpq-ssl.html).
  En producción, revisar el cifrado y la autenticación de cada salto según
  los límites de confianza. El ensayo tiene un solo proxy, un panel y una
  base. Su alcance se limita a fallos de las réplicas de API.

## Comprobación de lectura de un despliegue

Usar la revisión correspondiente a la versión desplegada de APU y definir
`APU_PUBLIC_ORIGIN` con el origen HTTPS autorizado del panel y de la API,
sin barra final, ruta, credenciales ni parámetros. Desde la raíz, en PowerShell
con Go instalado, ejecutar el siguiente comando.

```powershell
Set-Location backend
go run ./cmd/apu-verify -origin "$env:APU_PUBLIC_ORIGIN"
```

El [verificador](../backend/cmd/apu-verify/main.go) no sigue redirecciones,
no envía cookies ni credenciales y no usa el proxy del entorno. Requiere
acceso HTTPS directo y la CA en el almacén de confianza del sistema.
Aplica nueve segundos por petición y un máximo total de treinta segundos.
Se detiene al primer error sin mostrar el contenido de la respuesta.

| Lectura anónima | Resultado exigido |
| --- | --- |
| `GET /` | `200`, HTML y CSP que impide incrustar el panel |
| `GET /api/v1` | `200`, JSON de `apu-api` en estado `ready` con la versión esperada |
| `GET /api/v1/auth/me` | `401` con el código `unauthorized` |

Las tres respuestas deben acreditar TLS 1.2 o superior, certificado de
servidor válido durante al menos siete días, HSTS activo, `nosniff`,
`DENY` y `no-referrer`. El margen de siete días es un umbral de aviso para
renovación. Las dos lecturas de API deben incluir `no-store` y un identificador
de petición, sin emitir cookies. Un código de salida distinto de cero requiere
revisión antes de avanzar.

## Evidencia adicional para producción

Registrar el entorno, la revisión, la hora UTC y los resultados sin incluir
secretos, cookies, ubicaciones ni datos de familias.

- Verificar desde el proveedor, con acceso de lectura, el DNS, el certificado
  y su renovación, la exposición de puertos, las redes y las reglas de entrada.
  Restringir los puertos de aplicación a los servicios autorizados.
- Confirmar cuántas réplicas están disponibles, su distribución entre zonas,
  las comprobaciones internas y el drenaje de conexiones. Contrastar tasas
  de `5xx` y `429`, latencia, reconexiones WSS y receptores de PostgreSQL con
  la referencia anterior al despliegue.
- Confirmar alertas, copias cifradas, la última restauración probada y los
  objetivos de recuperación. Comprobar la redundancia del propio balanceador,
  del panel y de la base por separado.
- Ante fallos de autenticación, pérdida de réplicas o un aumento sostenido
  de errores, detener el despliegue y aplicar el [plan de reversión](despliegue.md#rollback).
  Los ensayos de carga y cortes reales requieren una ventana aprobada y un
  plan de recuperación. Los guiones del laboratorio solo se usan en Docker.
