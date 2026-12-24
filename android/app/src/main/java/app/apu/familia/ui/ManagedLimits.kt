package app.apu.familia.ui

import android.Manifest
import android.content.Intent
import android.os.Build
import android.provider.Settings
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.selection.toggleable
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.semantics.*
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.compose.LifecycleEventEffect
import app.apu.familia.ApuApplication
import app.apu.familia.limits.*
import kotlinx.coroutines.CancellationException

@Composable
internal fun ReleaseControls() {
    val context = LocalContext.current
    val app = context.applicationContext as? ApuApplication ?: return
    if (!app.blocking.installed) return
    val state by app.blocking.status.collectAsState()
    if (!state.running && !state.pendingRelease) return
    Column(Modifier.fillMaxWidth(), verticalArrangement = Arrangement.spacedBy(8.dp)) {
        Text(if (state.pendingRelease) "Liberación pendiente" else "Bloqueo activo",
            Modifier.semantics { heading() }, style = MaterialTheme.typography.titleMedium)
        if (state.pendingRelease) {
            Text("Android no confirmó la liberación de todas las aplicaciones. Vuelve a intentarlo.",
                color = MaterialTheme.colorScheme.error)
        } else {
            val labels = remember(state.paused) { state.paused.map { context.labelFor(it) } }
            val count = "En pausa · ${state.paused.size} de ${state.selected}"
            val summary = labels.joinToString(limit = 3, truncated = "y ${labels.size - 3} más")
            Text(if (labels.isEmpty()) count else "$count\n$summary", maxLines = 3, overflow = TextOverflow.Ellipsis)
            if (state.rejected > 0) Text("Android impidió algunos bloqueos.", color = MaterialTheme.colorScheme.error)
        }
        Button(onClick = { context.stopLimits() }, modifier = Modifier.fillMaxWidth()) {
            Text(if (state.pendingRelease) "Reintentar liberación" else "Detener y liberar")
        }
    }
}

@Composable
internal fun ManagedLimits(
    id: String, rules: List<AppLimit>, allowed: Boolean, busy: Boolean,
    start: (Set<ApprovedApp>) -> Unit,
) {
    val context = LocalContext.current
    val controller = (context.applicationContext as ApuApplication).blocking
    val state by controller.status.collectAsState()
    val monitoring by (context.applicationContext as ApuApplication).limits.monitoring.collectAsState()
    var owner by remember { mutableStateOf(controller.available()) }
    var notifications by remember { mutableStateOf(context.canNotifyLimits()) }
    var choosing by remember { mutableStateOf(false) }
    var message by remember { mutableStateOf("") }
    val permission = rememberLauncherForActivityResult(ActivityResultContracts.RequestPermission()) {
        notifications = context.canNotifyLimits()
        message = if (!notifications) "Habilita las notificaciones y sus canales en Ajustes." else ""
    }
    LifecycleEventEffect(Lifecycle.Event.ON_RESUME) {
        owner = controller.available()
        notifications = context.canNotifyLimits()
    }
    LifecycleEventEffect(Lifecycle.Event.ON_PAUSE) { choosing = false }
    Text("Bloqueo de aplicaciones", Modifier.semantics { heading() }, style = MaterialTheme.typography.titleLarge)
    if (!owner) {
        Text("Android requiere que APU administre este dispositivo o perfil de laboratorio. Los avisos siguen disponibles.")
        return
    }
    if (state.running || state.pendingRelease) return
    Text("Android pausa las aplicaciones que elijas cuando agotan sus minutos o están en descanso. La pausa termina cuando lo permiten todas sus reglas.")
    when {
        monitoring -> Text("Detén los avisos para cambiar al bloqueo con avisos.")
        rules.none { it.enabled } -> Text("Activa al menos una regla antes de elegir aplicaciones.")
        !allowed && rules.needsUsageAccess() -> Text("Se necesita acceso de uso para los límites de minutos.")
        !notifications -> {
            OutlinedButton(onClick = {
                if (Build.VERSION.SDK_INT >= 33 && message.isEmpty()) {
                    permission.launch(Manifest.permission.POST_NOTIFICATIONS)
                } else {
                    runCatching { context.startActivity(Intent(Settings.ACTION_APP_NOTIFICATION_SETTINGS)
                        .putExtra(Settings.EXTRA_APP_PACKAGE, context.packageName)) }
                        .onFailure { message = "Abre Ajustes y habilita las notificaciones de APU." }
                }
            }, modifier = Modifier.fillMaxWidth()) { Text("Permitir notificaciones") }
        }
        else -> Button(onClick = { choosing = true }, enabled = !busy, modifier = Modifier.fillMaxWidth()) {
            Text("Elegir qué bloquear")
        }
    }
    if (message.isNotEmpty() && !notifications) Text(message)
    if (!choosing) return
    var options by remember { mutableStateOf<Map<ApprovedApp, String>?>(null) }
    var selected by remember { mutableStateOf(emptySet<ApprovedApp>()) }
    var failed by remember { mutableStateOf(false) }
    LaunchedEffect(id, rules) {
        try { options = controller.choices(context, rules) }
        catch (cancel: CancellationException) { throw cancel }
        catch (_: Exception) { failed = true }
    }
    AlertDialog(
        onDismissRequest = { choosing = false },
        title = { Text("Aplicaciones de esta sesión") },
        text = {
            Column(Modifier.verticalScroll(rememberScrollState()), verticalArrangement = Arrangement.spacedBy(12.dp)) {
                Text("Android impedirá abrirlas y ocultará sus notificaciones. Elige solo aplicaciones que puedas dejar de usar.")
                if (rules.any { it.enabled && it.target.isEmpty() }) {
                    Text("El descanso general se aplicará a todas las que marques.")
                }
                Text("Puedes detener el bloqueo desde APU o su notificación. Si Android interrumpe la sesión, vuelve a abrir APU para liberarlas.")
                when {
                    failed -> Text("No se pudieron comprobar las aplicaciones.", color = MaterialTheme.colorScheme.error)
                    options == null -> LinearProgressIndicator(Modifier.fillMaxWidth())
                    options.isNullOrEmpty() -> Text("No hay aplicaciones compatibles con las reglas activas. Se excluyen el sistema y los servicios esenciales.")
                    else -> options.orEmpty().forEach { (app, label) ->
                        val checked = app in selected
                        Row(Modifier.fillMaxWidth().heightIn(min = 56.dp).toggleable(
                            value = checked, enabled = checked || selected.size < MAX_RULES, role = Role.Checkbox,
                            onValueChange = { selected = if (it) selected + app else selected - app },
                        ), verticalAlignment = Alignment.CenterVertically) {
                            Checkbox(checked = checked, onCheckedChange = null)
                            Column(Modifier.weight(1f).padding(start = 12.dp)) {
                                Text(label, style = MaterialTheme.typography.titleSmall)
                                Text(app.target, style = MaterialTheme.typography.bodySmall)
                            }
                        }
                    }
                }
                if (selected.size == MAX_RULES) Text("Máximo de $MAX_RULES aplicaciones.")
            }
        },
        confirmButton = {
            TextButton(onClick = {
                choosing = false
                start(selected)
            }, enabled = selected.isNotEmpty() && !busy && !monitoring) { Text("Activar bloqueo") }
        },
        dismissButton = { TextButton(onClick = { choosing = false }) { Text("Cancelar") } },
    )
}
