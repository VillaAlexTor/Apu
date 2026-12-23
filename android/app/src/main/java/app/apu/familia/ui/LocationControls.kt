package app.apu.familia.ui

import android.Manifest
import android.os.Build
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.selection.toggleable
import androidx.compose.ui.Alignment
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.unit.dp
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import app.apu.familia.ApuApplication
import app.apu.familia.location.locationAllowed
import app.apu.familia.pairing.Link
import app.apu.familia.pairing.LocationAccess
import app.apu.familia.pairing.LocationPhase

@Composable
internal fun LocationControls(link: Link?, busy: Boolean, refresh: () -> Unit) {
    val context = LocalContext.current
    val sharing = (context.applicationContext as ApuApplication).sharing
    val status by sharing.ui.collectAsStateWithLifecycle()
    val request = link?.location
    var zones by remember(request?.consentId, request?.phase) { mutableStateOf(request?.geofences == true) }
    var awaiting by remember { mutableStateOf<LocationAccess?>(null) }
    var warning by remember(request?.consentId) { mutableStateOf("") }
    var stopping by remember { mutableStateOf(false) }
    LaunchedEffect(status.stopping) {
        if (stopping && !status.stopping) refresh()
        stopping = status.stopping
    }

    val launcher = rememberLauncherForActivityResult(ActivityResultContracts.RequestMultiplePermissions()) {
        val selected = awaiting
        awaiting = null
        if (selected == null || request?.consentId != selected.consentId) return@rememberLauncherForActivityResult
        if (context.locationAllowed()) {
            warning = ""
            sharing.start(selected, zones)
        } else {
            warning = "No se inició el envío. APU necesita acceso a la ubicación y una notificación visible. Puedes cambiar los permisos en Ajustes."
        }
    }

    when {
        status.running -> {
            Text("Ubicación compartida", style = MaterialTheme.typography.titleMedium)
            Text(status.message)
            if (zones) Text("La familia también puede ver entradas y salidas de zonas.")
            Button(onClick = { sharing.stop() }, modifier = Modifier.fillMaxWidth()) {
                Text("Detener ubicación")
            }
        }
        status.stopping -> Text(status.message)
        request != null -> {
            val paused = request.phase == LocationPhase.Paused
            Text(
                when (request.phase) {
                    LocationPhase.Pending -> "Solicitan tu ubicación"
                    LocationPhase.Active -> "Envío detenido en este teléfono"
                    LocationPhase.Paused -> "Ubicación en pausa"
                },
                style = MaterialTheme.typography.titleMedium,
            )
            if (!paused) {
                Text("Los tutores asignados y administradores de ${link.organization} podrán ver tu posición y la hora en el mapa de ${link.family}.")
                Text("Se intentará enviar una posición por minuto mientras la notificación esté activa, incluso con la pantalla apagada. El historial se conserva hasta ${request.historyDays} días según el plan actual.")
                Text("Puedes elegir ubicación aproximada y detener el envío desde la notificación. Tras una hora sin confirmar el permiso, APU detiene la captura. Al detener, se borra la cola local cifrada.")
                if (request.phase == LocationPhase.Pending) {
                    Row(
                        Modifier.fillMaxWidth().heightIn(min = 48.dp).toggleable(
                            value = zones, enabled = awaiting == null && !busy, role = Role.Checkbox,
                            onValueChange = { zones = it },
                        ),
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(12.dp),
                    ) {
                        Checkbox(checked = zones, onCheckedChange = null)
                        Text("También permito que la familia defina zonas y consulte cuándo entro o salgo. Es opcional.")
                    }
                } else if (zones) {
                    Text("Esta autorización incluye eventos de entrada y salida de zonas.")
                }
                if (warning.isNotBlank()) Text(warning, color = MaterialTheme.colorScheme.error)
                Button(
                    modifier = Modifier.fillMaxWidth(),
                    enabled = !busy && awaiting == null,
                    onClick = {
                        awaiting = request
                        launcher.launch(buildList {
                            add(Manifest.permission.ACCESS_COARSE_LOCATION)
                            add(Manifest.permission.ACCESS_FINE_LOCATION)
                            if (Build.VERSION.SDK_INT >= 33) add(Manifest.permission.POST_NOTIFICATIONS)
                        }.toTypedArray())
                    },
                ) { Text("Aceptar y compartir ubicación") }
            }
            OutlinedButton(
                onClick = { sharing.decline(request) },
                enabled = !busy && awaiting == null,
                modifier = Modifier.fillMaxWidth(),
            ) {
                Text(if (request.phase == LocationPhase.Pending) "Rechazar solicitud" else "Retirar autorización")
            }
        }
        link != null -> {
            Text("Sin módulos activos", style = MaterialTheme.typography.titleMedium)
            Text(status.message.ifEmpty { "Este teléfono no comparte su ubicación. Puedes finalizar el vínculo en cualquier momento." })
        }
    }
}
