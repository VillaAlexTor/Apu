package app.apu.familia.ui

import android.content.Intent
import android.os.Build
import android.provider.Settings
import androidx.activity.compose.BackHandler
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
import androidx.compose.ui.unit.dp
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.compose.LifecycleEventEffect
import app.apu.familia.ApuApplication
import app.apu.familia.BuildConfig
import app.apu.familia.data.wire.DailyReport
import app.apu.familia.pairing.Link
import app.apu.familia.pairing.UsageAccess
import app.apu.familia.usage.previewUsage
import app.apu.familia.usage.usageAllowed
import app.apu.familia.usage.reportingZone
import java.time.Instant
import java.time.LocalDate
import java.time.format.DateTimeFormatter
import java.util.Locale
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Job
import kotlinx.coroutines.launch

@Composable
internal fun UsageScreen(link: Link, access: UsageAccess, refreshing: Boolean, refresh: () -> Unit, back: () -> Unit) {
    val context = LocalContext.current
    val app = context.applicationContext as ApuApplication
    val protocol = app.usage
    val scope = rememberCoroutineScope()
    val scroll = rememberScrollState()
    var allowed by remember { mutableStateOf(context.usageAllowed()) }
    var yesterday by remember { mutableStateOf(false) }
    var apps by remember { mutableStateOf(false) }
    var includeStatus by remember { mutableStateOf(false) }
    var report by remember(access.revision, access.available) { mutableStateOf<DailyReport?>(null) }
    var checking by remember { mutableStateOf<Job?>(null) }
    var sending by remember { mutableStateOf(false) }
    var message by remember { mutableStateOf("") }
    var confirm by remember { mutableStateOf(false) }
    var goal by remember(access.id) { mutableStateOf<Int?>(null) }
    var savingGoal by remember { mutableStateOf(false) }
    var limits by remember(access.id) { mutableStateOf(false) }
    val busy = refreshing || checking != null || sending || savingGoal

    LaunchedEffect(access.id) {
        try {
            goal = app.dailyGoals.read(access.id)
        } catch (cancel: CancellationException) {
            throw cancel
        } catch (_: Exception) {
            message = "No se pudo leer la meta local."
        }
    }

    fun saveGoal(value: Int?) {
        if (busy) return
        savingGoal = true
        scope.launch {
            try {
                app.dailyGoals.save(access.id, value)
                goal = value
                message = if (value == null) "Meta eliminada." else "Meta guardada en este teléfono."
            } catch (cancel: CancellationException) {
                throw cancel
            } catch (_: Exception) {
                message = "No se pudo cambiar la meta. Comprueba el vínculo."
            } finally {
                savingGoal = false
            }
        }
    }

    LifecycleEventEffect(Lifecycle.Event.ON_RESUME) { allowed = context.usageAllowed() }
    LifecycleEventEffect(Lifecycle.Event.ON_PAUSE) {
        checking?.cancel()
        checking = null
        report = null
        apps = false
        includeStatus = false
        confirm = false
    }
    if (limits) {
        LimitScreen(access.id) { limits = false }
        return
    }
    BackHandler { if (!sending) back() }

    fun settings() {
        try {
            context.startActivity(Intent(Settings.ACTION_USAGE_ACCESS_SETTINGS))
        } catch (_: Exception) {
            message = "Abre Ajustes y busca Acceso de uso para APU Familia."
        }
    }

    fun preview() {
        if (busy) return
        message = ""
        checking = scope.launch {
            try {
                report = context.previewUsage(yesterday, apps, includeStatus)
                allowed = context.usageAllowed()
                if (report == null) {
                    message = "Android no tiene datos suficientes para este día. Prueba otra fecha o revisa el acceso."
                }
                scroll.scrollTo(0)
            } catch (cancel: CancellationException) {
                throw cancel
            } catch (_: Exception) {
                message = "No se pudo leer el resumen. Comprueba el acceso en Ajustes."
            } finally {
                checking = null
            }
        }
    }

    fun submit(approved: DailyReport?) {
        if (busy) return
        allowed = context.usageAllowed()
        if (approved != null && (!allowed || approved !== report || !access.available)) {
            report = null
            message = "Cambió el acceso. Vuelve a revisar el informe."
            return
        }
        sending = true
        message = ""
        report = null
        apps = false
        includeStatus = false
        scope.launch {
            try {
                val result = if (approved == null) protocol.erase(access) else protocol.share(access, approved)
                message = when (result) {
                    204 -> if (approved == null) "Informes borrados." else "Informe compartido una vez."
                    400 -> "Revisa la hora de este teléfono y prepara una vista previa nueva."
                    401, 403 -> "El vínculo no permite esta acción. Comprueba su estado."
                    409 -> "El informe ha cambiado. Revisa los datos antes de intentarlo de nuevo."
                    429 -> "Espera cinco minutos antes de volver a intentarlo."
                    else -> "No se pudo confirmar la operación. Comprueba el vínculo."
                }
            } catch (cancel: CancellationException) {
                throw cancel
            } catch (_: Exception) {
                message = "No llegó la confirmación. Comprueba el vínculo antes de volver a intentarlo."
            } finally {
                sending = false
            }
            scroll.scrollTo(0)
            refresh()
        }
    }

    Scaffold(contentWindowInsets = WindowInsets.safeDrawing) { insets ->
        Box(Modifier.fillMaxSize().padding(insets), contentAlignment = Alignment.TopCenter) {
            Column(
                Modifier.widthIn(max = 540.dp).fillMaxWidth().verticalScroll(scroll).padding(horizontal = 24.dp, vertical = 12.dp),
                verticalArrangement = Arrangement.spacedBy(16.dp),
            ) {
                TextButton(onClick = back, enabled = !sending, contentPadding = PaddingValues(0.dp)) { Text("Volver al vínculo") }
                Text("Tiempo de uso", Modifier.semantics { heading() }, style = MaterialTheme.typography.headlineLarge)
                ReleaseControls()
                if (message.isNotBlank()) {
                    Text(message, Modifier.semantics { liveRegion = LiveRegionMode.Polite }, color = MaterialTheme.colorScheme.primary)
                }
                if (busy) LinearProgressIndicator(Modifier.fillMaxWidth())
                val current = report
                if (BuildConfig.DEBUG && Build.VERSION.SDK_INT >= 28 && current == null) {
                    OutlinedButton(
                        onClick = { apps = false; includeStatus = false; limits = true },
                        enabled = !busy, modifier = Modifier.fillMaxWidth(),
                    ) { Text("Límites y horarios") }
                }
                when {
                    !access.available -> Text("El envío de informes está en pausa.")
                    Build.VERSION.SDK_INT < 28 -> Text("Para medir el tiempo de pantalla necesitas Android 9 o posterior.")
                    current != null && allowed -> {
                        ReportPreview(current, apps, includeStatus)
                        if (!yesterday) goal?.let { GoalComparison(it, current.minutes, current.partial) }
                        Text("Los tutores de ${link.family} y los administradores de ${link.organization} verán este informe hasta siete días. Reemplazará el del mismo día.")
                        Button(onClick = { submit(current) }, enabled = !busy, modifier = Modifier.fillMaxWidth()) {
                            Text("Compartir este informe")
                        }
                        OutlinedButton(onClick = { report = null; apps = false; includeStatus = false }, modifier = Modifier.fillMaxWidth()) {
                            Text("Descartar vista previa")
                        }
                    }
                    !allowed -> {
                        Text("APU necesita acceso de uso para calcular la vista previa y los minutos de las aplicaciones con límite. También lo consulta mientras tengas activos sus avisos.")
                        Text("Activa el acceso de uso para APU Familia en Ajustes y vuelve aquí. Podrás retirarlo en el mismo lugar. Tú eliges si compartes cada informe.")
                        Button(onClick = ::settings, enabled = !busy, modifier = Modifier.fillMaxWidth()) { Text("Abrir ajustes de acceso") }
                    }
                    else -> {
                        Text("Elige un día según la hora de Bolivia. La vista previa se queda en este teléfono hasta que decidas compartirla.")
                        SingleChoiceSegmentedButtonRow(Modifier.fillMaxWidth()) {
                            listOf("Hoy", "Ayer").forEachIndexed { i, day ->
                                SegmentedButton(
                                    selected = yesterday == (i == 1), shape = SegmentedButtonDefaults.itemShape(i, 2),
                                    onClick = { yesterday = i == 1; includeStatus = false; message = "" }, enabled = !busy,
                                ) { Text(day) }
                            }
                        }
                        UsageOption("Incluir nombres y minutos de hasta cinco aplicaciones", apps, !busy) { apps = it }
                        if (!yesterday) {
                            UsageOption("Incluir batería y conexión actuales", includeStatus, !busy) { includeStatus = it }
                        }
                        Button(onClick = ::preview, enabled = !busy, modifier = Modifier.fillMaxWidth()) {
                            Text("Ver en este teléfono")
                        }
                    }
                }
                if (allowed && current == null) {
                    if (access.available && !yesterday) DailyGoalEditor(goal, !busy, ::saveGoal)
                    TextButton(onClick = ::settings, enabled = !busy) { Text("Gestionar acceso en Ajustes") }
                }
                if (access.hasReports && current == null) {
                    HorizontalDivider()
                    TextButton(onClick = { confirm = true }, enabled = !busy) {
                        Text("Borrar mis informes", color = MaterialTheme.colorScheme.error)
                    }
                }
                Spacer(Modifier.height(8.dp))
            }
        }
    }
    if (confirm) {
        AlertDialog(
            onDismissRequest = { confirm = false },
            title = { Text("¿Borrar todos los informes?") },
            text = { Text("Se eliminarán los informes de este teléfono compartidos con ${link.family}. No podrás recuperarlos.") },
            dismissButton = { TextButton(onClick = { confirm = false }) { Text("Cancelar") } },
            confirmButton = {
                TextButton(onClick = { confirm = false; submit(null) }) { Text("Borrar", color = MaterialTheme.colorScheme.error) }
            },
        )
    }
}

@Composable
private fun UsageOption(label: String, value: Boolean, enabled: Boolean, change: (Boolean) -> Unit) {
    Row(
        Modifier.fillMaxWidth().heightIn(min = 48.dp).toggleable(
            value = value, enabled = enabled, role = Role.Checkbox, onValueChange = change,
        ),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(12.dp),
    ) {
        Checkbox(checked = value, onCheckedChange = null)
        Text(label)
    }
}

@Composable
internal fun ReportPreview(report: DailyReport, requestedApps: Boolean, requestedStatus: Boolean) {
    val date = LocalDate.parse(report.day).format(DateTimeFormatter.ofPattern("d 'de' MMMM", Locale.forLanguageTag("es-BO")))
    Text("Vista previa del $date", style = MaterialTheme.typography.titleMedium)
    Text("${duration(report.minutes)} de pantalla", style = MaterialTheme.typography.headlineSmall)
    Text("Estimación con la pantalla activa, incluso bloqueada. Hora de Bolivia.")
    if (report.partial) Text("Registro parcial. Android no conservó todos los intervalos.", color = MaterialTheme.colorScheme.tertiary)
    if (report.apps.isEmpty()) {
        Text(when {
            requestedApps -> "No hay aplicaciones identificables con un minuto de uso."
            report.snapshot != null -> "No se incluirán nombres de aplicaciones."
            else -> "Solo se enviará el total del día."
        })
    } else {
        report.apps.forEach { app ->
            Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(12.dp)) {
                Text(app.name, Modifier.weight(1f))
                Text(duration(app.minutes), style = MaterialTheme.typography.titleMedium)
            }
        }
        Text("Algunas aplicaciones pueden usarse a la vez o no aparecer.", style = MaterialTheme.typography.bodyMedium)
    }
    val state = report.snapshot
    if (state != null) {
        val time = Instant.parse(state.observedAt).atZone(reportingZone).format(DateTimeFormatter.ofPattern("HH:mm"))
        Text("Estado a las $time", style = MaterialTheme.typography.titleMedium)
        Text("Batería al ${state.batteryPercent} % · " + if (state.charging) "Cargando" else "Sin cargar")
        Text(when (state.internet) {
            "validated" -> "Internet verificado por Android"
            "offline" -> "Sin red activa"
            else -> "Internet sin verificar"
        })
    } else if (requestedStatus) {
        Text("Android no pudo leer el estado. No se incluirá en el informe.")
    }
}

internal fun duration(minutes: Int) = when {
    minutes < 60 -> "$minutes min"
    minutes % 60 == 0 -> "${minutes / 60} h"
    else -> "${minutes / 60} h ${minutes % 60} min"
}
