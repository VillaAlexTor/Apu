package app.apu.familia.ui

import android.Manifest
import android.content.Intent
import android.os.Build
import android.provider.Settings
import androidx.activity.compose.BackHandler
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.rememberScrollState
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
import app.apu.familia.limits.*
import app.apu.familia.usage.usageAllowed
import java.time.Instant
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch

private data class EditingLimit(val app: LocalApp, val previous: AppLimit? = null)

@Composable
internal fun LimitScreen(id: String, back: () -> Unit) {
    val context = LocalContext.current
    val store = (context.applicationContext as ApuApplication).limits
    val blocking = (context.applicationContext as ApuApplication).blocking
    val blockState by blocking.status.collectAsState()
    val monitoring by store.monitoring.collectAsState()
    val scope = rememberCoroutineScope()
    var rules by remember(id) { mutableStateOf<List<AppLimit>?>(null) }
    var apps by remember { mutableStateOf<List<LocalApp>?>(null) }
    var selecting by remember { mutableStateOf(false) }
    var choosingPause by remember(id) { mutableStateOf(false) }
    var editing by remember { mutableStateOf<EditingLimit?>(null) }
    var deleting by remember { mutableStateOf<AppLimit?>(null) }
    var reading by remember { mutableStateOf(Reading(Instant.now())) }
    var resumed by remember { mutableStateOf(true) }
    var allowed by remember { mutableStateOf(context.usageAllowed()) }
    var busy by remember { mutableStateOf(false) }
    var message by remember { mutableStateOf("") }
    var error by remember { mutableStateOf("") }
    var retry by remember { mutableIntStateOf(0) }
    val scroll = rememberScrollState()
    val editor = editing
    val list = rules

    fun closeStep() {
        editing = null
        selecting = false
        apps = null
        error = ""
    }
    fun leave() {
        if (busy) return
        if (choosingPause) choosingPause = false
        else if (selecting || editing != null) closeStep()
        else back()
    }

    BackHandler { leave() }
    LifecycleEventEffect(Lifecycle.Event.ON_PAUSE) {
        resumed = false
        choosingPause = false
        reading = Reading(Instant.now())
        apps = null
        deleting = null
    }
    LifecycleEventEffect(Lifecycle.Event.ON_RESUME) {
        resumed = true
        allowed = context.usageAllowed()
    }
    LaunchedEffect(id, retry) {
        try {
            rules = store.read(id)
        } catch (cancel: CancellationException) {
            throw cancel
        } catch (_: Exception) { error = "No se pudieron leer los límites. Comprueba el vínculo." }
    }
    LaunchedEffect(selecting, editor) { scroll.scrollTo(0) }
    LaunchedEffect(selecting, resumed) {
        if (selecting && resumed) {
            try {
                apps = context.launchableApps()
            } catch (cancel: CancellationException) {
                throw cancel
            } catch (_: Exception) {
                selecting = false
                error = "No se pudieron consultar las aplicaciones. Vuelve a intentarlo."
            }
        }
    }
    LaunchedEffect(list, resumed, selecting, editor) {
        if (!resumed || selecting || editor != null || list.isNullOrEmpty()) return@LaunchedEffect
        val reader = LimitReader()
        while (true) {
            allowed = context.usageAllowed()
            try {
                reading = reader.read(context, list)
            } catch (cancel: CancellationException) {
                throw cancel
            } catch (_: Exception) { reading = Reading(Instant.now()) }
            delay(15_000)
        }
    }

    fun change(previous: AppLimit?, item: AppLimit?, feedback: String) {
        if (busy) return
        busy = true
        error = ""
        scope.launch {
            try {
                val wasMonitoring = monitoring
                val wasBlocking = blockState.running
                if (wasMonitoring || wasBlocking) context.stopLimits()
                rules = store.change(id, previous, item)
                reading = Reading(Instant.now())
                closeStep()
                message = when {
                    wasBlocking -> "$feedback Se detuvo el bloqueo. Puedes volver a elegir qué bloquear."
                    wasMonitoring && rules.orEmpty().any { it.enabled } -> "$feedback Vuelve a activar los avisos."
                    else -> feedback
                }
                scroll.scrollTo(0)
            } catch (cancel: CancellationException) {
                throw cancel
            } catch (_: Exception) { error = "No se pudo guardar. Comprueba el vínculo y vuelve a intentarlo." }
            finally { busy = false }
        }
    }
    fun settings(intent: Intent) {
        try { context.startActivity(intent) }
        catch (_: Exception) { error = "Abre Ajustes manualmente para revisar los permisos." }
    }
    fun start(approved: Set<ApprovedApp> = emptySet()) {
        message = ""
        error = ""
        try {
            val personal = approved.isNotEmpty() && blocking.phone != null
            if ((personal || list.orEmpty().needsUsageAccess()) && !context.usageAllowed()) {
                allowed = false
                error = "Se perdió el acceso de uso. Revisa el permiso para iniciar la sesión."
            } else if (personal && !blocking.available()) {
                error = "Revisa el permiso para mostrar APU sobre otras aplicaciones."
            } else if (!context.canNotifyLimits()) {
                error = "Activa las notificaciones de APU y sus canales de avisos."
            } else context.startLimits(id, approved)
        } catch (_: Exception) { error = "No se pudo iniciar la sesión. Revisa los permisos." }
        if (approved.isNotEmpty() || error.isNotEmpty()) scope.launch { scroll.scrollTo(0) }
    }
    val notificationRequest = rememberLauncherForActivityResult(ActivityResultContracts.RequestPermission()) { start() }

    if (choosingPause && list != null && !monitoring && blocking.phone != null) {
        BlockingPicker(id, list, busy, dismiss = { choosingPause = false }) { start(it) }
        return
    }
    Scaffold(contentWindowInsets = WindowInsets.safeDrawing) { padding ->
        Box(Modifier.fillMaxSize().padding(padding), contentAlignment = Alignment.TopCenter) {
            Column(
                Modifier.widthIn(max = 540.dp).fillMaxWidth().verticalScroll(scroll)
                    .imePadding().padding(horizontal = 24.dp, vertical = 12.dp),
                verticalArrangement = Arrangement.spacedBy(14.dp),
            ) {
                TextButton(onClick = ::leave, enabled = !busy, contentPadding = PaddingValues(0.dp)) {
                    Text(when {
                        editor != null || selecting -> "Volver a límites"
                        id == LOCAL_LIMITS -> "Volver al inicio de APU"
                        else -> "Volver a tiempo de uso"
                    })
                }
                ReleaseControls()
                if (blockState.running) {
                    Text("Guardar, pausar o eliminar una regla detendrá el bloqueo de todas las aplicaciones elegidas.")
                }
                if (error.isNotEmpty()) {
                    Text(error, Modifier.semantics { liveRegion = LiveRegionMode.Polite }, color = MaterialTheme.colorScheme.error)
                    if (!allowed && (blocking.phone != null || list.orEmpty().needsUsageAccess())) {
                        TextButton(onClick = { settings(Intent(Settings.ACTION_USAGE_ACCESS_SETTINGS)) }) {
                            Text("Revisar permiso en Ajustes")
                        }
                    }
                    if (list == null) TextButton(onClick = { retry++; error = "" }) { Text("Reintentar") }
                }
                when {
                    list == null -> if (error.isEmpty()) LinearProgressIndicator(Modifier.fillMaxWidth())
                    editor != null -> LimitEditor(
                        id, editor.app, editor.previous, list.freeDays(editor.app.target, editor.previous), busy,
                        { change(editor.previous, it, "Límite guardado.") }, ::closeStep,
                    )
                    selecting -> AppPicker(apps, list) {
                        selecting = false
                        apps = null
                        editing = EditingLimit(it)
                    }
                    else -> {
                        Text("Límites y horarios", Modifier.semantics { heading() }, style = MaterialTheme.typography.headlineLarge)
                        Text(if (id == LOCAL_LIMITS) "Modo personal sin vínculo. Tus reglas se guardan en este teléfono y no se comparten con una familia."
                            else "Elige cuánto tiempo usar cada aplicación y cuándo descansar. Las reglas se quedan en este teléfono.")
                        if (message.isNotEmpty()) Text(message, Modifier.semantics { liveRegion = LiveRegionMode.Polite })
                        if (list.size < MAX_RULES) {
                            Button(onClick = { selecting = true; message = ""; error = "" },
                                enabled = !busy, modifier = Modifier.fillMaxWidth()) { Text("Elegir aplicación") }
                            if (list.none { it.target.isEmpty() }) {
                                OutlinedButton(onClick = { editing = EditingLimit(LocalApp("", "Descanso general")); message = "" },
                                    enabled = !busy, modifier = Modifier.fillMaxWidth()) { Text("Añadir descanso general") }
                            }
                        } else Text("Ya tienes $MAX_RULES reglas. Elimina una para añadir otra.")
                        if (list.isNotEmpty()) {
                            HorizontalDivider()
                            Text("Hoy en Bolivia", Modifier.semantics { heading() }, style = MaterialTheme.typography.titleLarge)
                            if (reading.partial) Text("Registro parcial. Pueden faltar minutos de uso.")
                            if (busy) LinearProgressIndicator(Modifier.fillMaxWidth())
                            list.forEachIndexed { index, item ->
                                key(item.target, item.rule.days) {
                                    val label = remember(item.target, resumed) { context.labelFor(item.target) }
                                    val last = list.getOrNull(index + 1)?.target != item.target
                                    val canAdd = last && list.size < MAX_RULES && list.freeDays(item.target) != 0
                                    LimitRow(item, label, reading, busy, canAdd, {
                                        editing = EditingLimit(LocalApp(item.target, label), item)
                                        message = ""
                                    }, {
                                        change(item, item.copy(enabled = !item.enabled),
                                            if (item.enabled) "Regla en pausa." else "Regla reanudada.")
                                    }, { deleting = item }, {
                                        editing = EditingLimit(LocalApp(item.target, label))
                                        message = ""
                                    })
                                }
                            }
                            if (!blockState.running && !blockState.pendingRelease) {
                                Text(if (monitoring) "Avisos activos" else "Avisos desactivados",
                                    Modifier.semantics { heading() }, style = MaterialTheme.typography.titleLarge)
                                Text(if (list.needsUsageAccess()) "APU revisa los minutos en este teléfono mientras la pantalla está encendida."
                                    else "APU comprueba el horario con la pantalla encendida, sin leer el uso de las aplicaciones.")
                                Text("Puedes detener los avisos desde la notificación. Los avisos no bloquean otras aplicaciones.")
                                if (monitoring) {
                                    Button(onClick = { context.stopLimits() }, modifier = Modifier.fillMaxWidth()) { Text("Detener avisos") }
                                } else if (!allowed && list.needsUsageAccess()) {
                                    Text("Para calcular los minutos y recibir avisos, permite el acceso de uso de APU.")
                                    OutlinedButton(onClick = { settings(Intent(Settings.ACTION_USAGE_ACCESS_SETTINGS)) }) {
                                        Text("Revisar acceso de uso")
                                    }
                                } else {
                                    val enableAlerts: () -> Unit = {
                                        if (Build.VERSION.SDK_INT >= 33 && !context.canNotifyLimits()) {
                                            notificationRequest.launch(Manifest.permission.POST_NOTIFICATIONS)
                                        } else start()
                                    }
                                    val enabled = !busy && list.any { it.enabled }
                                    if (blocking.available() && context.canNotifyLimits()) {
                                        OutlinedButton(onClick = enableAlerts, enabled = enabled, modifier = Modifier.fillMaxWidth()) {
                                            Text("Activar avisos")
                                        }
                                    } else {
                                        Button(onClick = enableAlerts, enabled = enabled, modifier = Modifier.fillMaxWidth()) {
                                            Text("Activar avisos")
                                        }
                                    }
                                    if (!context.canNotifyLimits()) {
                                        TextButton(onClick = {
                                            settings(Intent(Settings.ACTION_APP_NOTIFICATION_SETTINGS)
                                                .putExtra(Settings.EXTRA_APP_PACKAGE, context.packageName))
                                        }) { Text("Configurar notificaciones") }
                                    }
                                }
                                if (blocking.installed) {
                                    HorizontalDivider()
                                    ManagedLimits(id, list, allowed, busy, choosePause = { choosingPause = true }) { start(it) }
                                }
                            }
                        }
                        if (blocking.phone == null && (!blocking.installed || !blocking.available())) {
                            HorizontalDivider()
                            Text("Bloqueo del sistema", style = MaterialTheme.typography.titleMedium)
                            Text("Para pausar una aplicación al agotar sus minutos, abre Bienestar digital en Ajustes y configura su temporizador si está disponible. Los ajustes de Android son independientes de APU.")
                            TextButton(onClick = { settings(Intent(Settings.ACTION_SETTINGS)) }) { Text("Abrir ajustes de Android") }
                        }
                        Spacer(Modifier.height(8.dp))
                    }
                }
            }
        }
    }
    deleting?.let { item ->
        AlertDialog(
            onDismissRequest = { deleting = null },
            title = { Text("¿Eliminar esta regla?") },
            text = { Text("Se quitará esta regla de ${context.labelFor(item.target)}. Días seleccionados · ${daysText(item.rule.days)}.") },
            confirmButton = { TextButton(onClick = {
                deleting = null
                change(item, null, "Regla eliminada.")
            }) { Text("Eliminar regla") } },
            dismissButton = { TextButton(onClick = { deleting = null }) { Text("Cancelar") } },
        )
    }
}

@Composable
private fun AppPicker(apps: List<LocalApp>?, list: List<AppLimit>, choose: (LocalApp) -> Unit) {
    Text("Elegir aplicación", Modifier.semantics { heading() }, style = MaterialTheme.typography.headlineMedium)
    Text("Elige una aplicación sin reglas. Puedes añadir días desde un límite que ya tengas.")
    var query by remember { mutableStateOf("") }
    OutlinedTextField(query, { query = it.take(80) }, label = { Text("Buscar aplicación") },
        singleLine = true, modifier = Modifier.fillMaxWidth())
    if (apps == null) {
        LinearProgressIndicator(Modifier.fillMaxWidth())
        return
    }
    val matches = apps.filter { it.name.contains(query.trim(), true) || it.target.contains(query.trim(), true) }
    val matching = matches.filter { app -> list.none { it.target == app.target } }
    if (matching.isEmpty()) Text(if (matches.isEmpty()) "No se encontraron aplicaciones."
        else "Ya hay reglas para estas aplicaciones. Vuelve a límites para editarlas.")
    var count by remember(query) { mutableIntStateOf(15) }
    matching.take(count).forEach { item ->
        TextButton(onClick = { choose(item) }, modifier = Modifier.fillMaxWidth()) {
            Column(Modifier.fillMaxWidth()) {
                Text(item.name, style = MaterialTheme.typography.titleMedium)
                Text(item.target, style = MaterialTheme.typography.bodyMedium)
            }
        }
    }
    if (matching.size > count) TextButton(onClick = { count += 15 }) { Text("Ver más aplicaciones") }
}

@Composable
private fun LimitRow(
    item: AppLimit, name: String, reading: Reading, busy: Boolean, canAdd: Boolean,
    edit: () -> Unit, toggle: () -> Unit, remove: () -> Unit, add: () -> Unit,
) {
    val used = reading.minutes[item.target]
    val status = item.rule.status(reading.time, used)
    Column(verticalArrangement = Arrangement.spacedBy(6.dp)) {
        Text(name, Modifier.semantics { heading() }, style = MaterialTheme.typography.titleMedium)
        Text(daysText(item.rule.days))
        item.rule.minutes?.let { minutes ->
            Text(when {
                !item.enabled -> "Límite de ${duration(minutes)}"
                status.budget == null -> "Límite de ${duration(minutes)} · Esta regla no se aplica hoy."
                used == null -> "Límite de ${duration(minutes)} · Uso sin verificar"
                status.reached -> "${duration(used)} de ${duration(minutes)} · Límite alcanzado"
                else -> "${duration(used)} de ${duration(minutes)} · Quedan ${duration(minutes - used)}"
            })
            if (item.enabled && used != null && status.budget != null) {
                LinearProgressIndicator(
                    progress = { (used.toFloat() / minutes).coerceAtMost(1f) },
                    modifier = Modifier.fillMaxWidth(),
                    trackColor = MaterialTheme.colorScheme.onSurface.copy(alpha = .12f),
                    drawStopIndicator = {},
                )
            }
        }
        item.rule.rest?.let { rest ->
            Text(if (item.enabled && status.resting) "En descanso hasta las ${clockText(rest.end)}"
                else "Descanso de ${restText(rest)}")
        }
        if (!item.enabled) Text("En pausa", color = MaterialTheme.colorScheme.tertiary)
        FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
            TextButton(onClick = edit, enabled = !busy) { Text("Editar") }
            TextButton(onClick = toggle, enabled = !busy) { Text(if (item.enabled) "Pausar" else "Reanudar") }
            TextButton(onClick = remove, enabled = !busy) { Text("Eliminar", color = MaterialTheme.colorScheme.error) }
            if (canAdd) TextButton(onClick = add, enabled = !busy) { Text("Añadir otro horario") }
        }
        HorizontalDivider()
    }
}
