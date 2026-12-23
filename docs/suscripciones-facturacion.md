# Suscripciones y facturación

**Nota:** este documento define comportamiento técnico, no constituye una oferta
comercial ni asesoría tributaria.

## Implementación actual

Cada alta inicia una prueba Familiar de 14 días. La migración asigna la misma
prueba a las organizaciones existentes y elige Profesional si tienen más de cinco
familias o membresías. Los datos se conservan incluso si exceden el mayor plan.
Se cuentan las membresías activas y suspendidas, incluido el propietario,
y las invitaciones vigentes. Una invitación vencida o revocada libera su plaza. Solo los
dispositivos vinculados consumen cupo.
Las altas y cambios de plan bloquean la misma fila al validar la capacidad.
Un cambio de plan conserva el estado y las fechas. No hay precios publicados,
por lo que el precio y la moneda de la tarifa quedan sin definir en auditoría.

El operador puede cambiar de plan y pausar o reanudar el servicio. El propietario
puede cancelar la renovación de una prueba o periodo vigente. Las acciones
requieren segundo factor, contraseña actual y versión de la suscripción.
La pausa no amplía la vigencia. Al terminar el periodo cancelado se cierra
el acceso. El vencimiento sin renovación suspende el servicio automáticamente.

Un fallo de renovación conserva el acceso hasta el vencimiento y concede lectura
durante `APU_SUBSCRIPTION_GRACE` (72 horas por defecto, de 0 a 720 horas).
Después se bloquea al tutor. Los administradores conservan el directorio y
la retirada de tutores. La suspensión de la organización sigue prevaleciendo.
El estado efectivo se calcula en cada operación con el reloj del servidor.

## Simulador local

Compose local habilita `APU_BILLING_SIMULATOR=true`. El binario lo desactiva
por defecto y rechaza habilitarlo fuera de `local` o `test`. Usa una base
aislada de pruebas. Cada aprobación sustituye la prueba por un mes simulado o
extiende desde el vencimiento si el periodo sigue pagado. Los fallos repetidos
no amplían la gracia. Los importes están expresados en unidades menores de la
moneda elegida y son exclusivamente de prueba. El simulador no recoge tarjetas
ni hace solicitudes de cobro. No hay checkout ni webhook público.

En **Planes** de `/platform`, **Historial de pagos simulados** muestra las
diez pruebas más recientes de la organización seleccionada. Se ordenan por
versión de la suscripción, empezando por la última operación confirmada.
Cada entrada muestra el resultado, el importe con moneda y la hora de La Paz.
El historial se omite en los paneles de cliente y cuando se desactiva el
simulador. Repetir el mismo evento con los mismos datos devuelve la situación
actual sin añadir otro pago ni prolongar el periodo una segunda vez.

## Ciclo objetivo con proveedor de pagos

```text
prospect → trial → active → past_due → suspended → terminated
                         └→ cancelled (vigente hasta fin de periodo)
```

El proveedor de pagos es autoridad para el estado de cobro. APU mantiene una
réplica mínima: proveedor, customer reference, subscription reference, plan,
estado, periodo actual y timestamps.

## Reglas

- No almacenar números completos de tarjeta ni códigos de seguridad.
- Procesar webhooks con firma, timestamp y deduplicación por `event_id`.
- No activar beneficios por una respuesta de navegador no verificada.
- Una renovación fallida inicia un periodo de gracia configurable.
- Cancelar impide la siguiente renovación, pero conserva acceso hasta el fin
  del periodo pagado salvo fraude o riesgo de seguridad.
- Cambios de plan deben registrar precio, moneda, fecha efectiva y actor.
- Reembolsos y ajustes requieren autorización del operador.

## Integración futura

La interfaz de facturación debe encapsular el proveedor para poder cambiar entre
Stripe, Mercado Pago u otro servicio sin contaminar el dominio. El webhook
actualiza una máquina de estados idempotente y publica eventos internos.

## Datos y privacidad

Solo se almacenan referencias necesarias para operar la cuenta. Las facturas y
datos fiscales se conservan según obligaciones legales aplicables y separados de
los datos de ubicación.

## Estados de acceso

El backend debe consultar el estado local verificado antes de permitir nuevas
operaciones. Los jobs de reconciliación detectan divergencias entre proveedor y
APU y las dejan visibles para soporte.

