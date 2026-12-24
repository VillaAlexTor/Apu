package app.apu.familia.ui

import android.app.TimePickerDialog
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.selection.toggleable
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.semantics.*
import androidx.compose.ui.text.input.KeyboardCapitalization
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.unit.dp
import app.apu.familia.ApuApplication
import app.apu.familia.limits.*
import app.apu.familia.usage.goalMinutes
import java.time.DayOfWeek
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.launch

private val weekdays = listOf("Lunes", "Martes", "Miércoles", "Jueves", "Viernes", "Sábado", "Domingo")

internal fun daysText(days: Int): String = when (days) {
    EVERY_DAY -> "Todos los días"
    31 -> "Lunes a viernes"
    96 -> "Sábado y domingo"
    else -> weekdays.filterIndexed { i, _ -> days and (1 shl i) != 0 }.joinToString(", ") { it.take(3) }
}

internal fun restText(rest: Rest): String =
    "${clockText(rest.start)} a ${clockText(rest.end)}" + if (rest.end < rest.start) " del día siguiente" else ""

@Composable
private fun TimeChoice(label: String, minute: Int, change: (Int) -> Unit) {
    val context = LocalContext.current
    var showing by remember { mutableStateOf(false) }
    OutlinedButton(onClick = { showing = true }, modifier = Modifier.heightIn(min = 48.dp)) {
        Text("$label ${clockText(minute)}")
    }
    if (showing) {
        DisposableEffect(context) {
            val picker = TimePickerDialog(context, { _, h, m -> change(h * 60 + m) }, minute / 60, minute % 60, true)
            picker.setOnDismissListener { showing = false }
            picker.show()
            onDispose { picker.dismiss() }
        }
    }
}

@Composable
internal fun LimitEditor(
    id: String, app: LocalApp, previous: AppLimit?, availableDays: Int, busy: Boolean,
    save: (AppLimit) -> Unit, cancel: () -> Unit,
) {
    val global = app.target.isEmpty()
    val initial = previous?.rule
    var input by remember { mutableStateOf(initial?.minutes?.toString() ?: if (initial == null && !global) "60" else "") }
    var days by remember { mutableIntStateOf(initial?.days ?: availableDays) }
    var schedule by remember { mutableStateOf(global || initial?.rest != null) }
    var start by remember { mutableIntStateOf(initial?.rest?.start ?: 1320) }
    var end by remember { mutableIntStateOf(initial?.rest?.end ?: 360) }
    var importing by remember { mutableStateOf(false) }
    var code by remember { mutableStateOf("") }
    var imported by remember { mutableStateOf(false) }
    val minutes = goalMinutes(input)
    val badMinutes = input.isNotEmpty() && minutes == null
    val occupied = EVERY_DAY xor availableDays
    val conflict = days and occupied
    val valid = !badMinutes && days != 0 && conflict == 0 && (minutes != null || schedule) && (!schedule || start != end)
    Text(app.name, Modifier.semantics { heading() }, style = MaterialTheme.typography.headlineMedium)
    if (!global) Text(app.target, style = MaterialTheme.typography.bodyMedium)
    Text("Hora de Bolivia. Los minutos se reinician a medianoche.")
    if (!importing) {
        TextButton(onClick = { importing = true }) { Text("Usar código de horario") }
    } else {
        val application = LocalContext.current.applicationContext as ApuApplication
        val scope = rememberCoroutineScope()
        var loading by remember { mutableStateOf(false) }
        var feedback by remember { mutableStateOf("") }
        val proposed = RuleCode.read(code)
        val incompatible = global && proposed?.minutes != null
        Text(if (id == LOCAL_LIMITS) "Escribe el código de horario. APU lo comprueba en este teléfono."
            else "Escribe el código del panel o consulta el último que enviaron a este teléfono. La consulta no comparte la aplicación elegida.")
        if (id != LOCAL_LIMITS) OutlinedButton(onClick = {
            loading = true
            feedback = ""
            code = ""
            scope.launch {
                try {
                    code = application.usage.proposal(id).orEmpty()
                    feedback = if (code.isEmpty()) "No hay ninguna propuesta pendiente." else "Propuesta recibida. Revisa los valores antes de guardar."
                } catch (cancel: CancellationException) {
                    throw cancel
                } catch (_: Exception) {
                    feedback = "No se pudo consultar la propuesta. Revisa la conexión y el vínculo."
                } finally {
                    loading = false
                }
            }
        }, enabled = !loading) { Text("Consultar propuesta familiar") }
        if (loading) LinearProgressIndicator(Modifier.fillMaxWidth())
        if (feedback.isNotEmpty()) Text(feedback, Modifier.semantics { liveRegion = LiveRegionMode.Polite })
        OutlinedTextField(
            code, { if (it.length <= 16) { code = it; feedback = "" } }, label = { Text("Código de 9 caracteres") },
            enabled = !loading,
            keyboardOptions = KeyboardOptions(capitalization = KeyboardCapitalization.Characters, autoCorrectEnabled = false),
            singleLine = true, modifier = Modifier.fillMaxWidth(),
            isError = incompatible || (code.length >= 9 && proposed == null),
            supportingText = { Text(when {
                incompatible -> "Elige una aplicación para usar un límite de minutos."
                code.length >= 9 && proposed == null -> "Comprueba el código del panel."
                else -> "Es una propuesta. Puedes cambiarla antes de guardar."
            }) },
        )
        FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
            TextButton(onClick = { importing = false; code = "" }) { Text("Cerrar") }
            TextButton(onClick = {
                if (proposed != null) {
                    input = proposed.minutes?.toString().orEmpty()
                    days = proposed.days
                    schedule = proposed.rest != null
                    proposed.rest?.let { start = it.start; end = it.end }
                    importing = false
                    code = ""
                    imported = true
                }
            }, enabled = proposed != null && !incompatible) { Text("Revisar propuesta") }
        }
    }
    if (imported) Text("Comprueba los días y las horas antes de guardar.", color = MaterialTheme.colorScheme.primary)
    if (!global) {
        OutlinedTextField(
            input, { if (it.length <= 4 && it.all { c -> c in '0'..'9' }) input = it },
            modifier = Modifier.fillMaxWidth(), label = { Text("Minutos al día") },
            keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Number),
            isError = badMinutes, singleLine = true, supportingText = {
                Text(when {
                    badMinutes -> "Escribe de 1 a 1440 minutos."
                    minutes != null -> "Límite de ${duration(minutes)} al día."
                    else -> "Sin límite de minutos. Elige un horario."
                })
            },
        )
        Row(
            Modifier.fillMaxWidth().heightIn(min = 48.dp).toggleable(schedule, role = Role.Switch) { schedule = it },
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Text("Horario de descanso", Modifier.weight(1f), style = MaterialTheme.typography.titleMedium)
            Switch(checked = schedule, onCheckedChange = null)
        }
    }
    if (schedule) {
        FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
            TimeChoice("Desde", start) { start = it }
            TimeChoice("Hasta", end) { end = it }
        }
        if (start == end) Text("El inicio y el final deben ser distintos.", color = MaterialTheme.colorScheme.error)
        if (end < start) Text("El descanso termina al día siguiente.")
    }
    Text("Días de aplicación", Modifier.semantics { heading() }, style = MaterialTheme.typography.titleMedium)
    if (occupied != 0) {
        Text("Días reservados por otras reglas · ${daysText(occupied)}")
    }
    FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
        DayOfWeek.entries.forEach { day ->
            val bit = dayBit(day)
            val name = weekdays[day.ordinal]
            FilterChip(
                selected = days and bit != 0, onClick = { days = days xor bit },
                enabled = (availableDays or conflict) and bit != 0,
                label = { Text(name.take(3)) },
                modifier = Modifier.heightIn(min = 48.dp).semantics { contentDescription = name },
            )
        }
    }
    Text(if (days == 0) "Selecciona al menos un día." else daysText(days),
        color = if (days == 0) MaterialTheme.colorScheme.error else MaterialTheme.colorScheme.onSurface)
    if (conflict != 0) {
        Text("Quita los días que coinciden con otra regla · ${daysText(conflict)}",
            Modifier.semantics { liveRegion = LiveRegionMode.Polite }, color = MaterialTheme.colorScheme.error)
        TextButton(onClick = { days = availableDays }) { Text("Usar los días libres") }
    } else if (days == EVERY_DAY) {
        Text("Desmarca algunos días para poder darles otro horario después.")
    }
    if (schedule && minutes != null) Text("El aviso de descanso se aplica aunque queden minutos.")
    if (previous?.enabled == false) Text("El límite seguirá en pausa al guardar.")
    Button(
        onClick = {
            if (valid) save(AppLimit(app.target, Rule(minutes, days, if (schedule) Rest(start, end) else null),
                enabled = previous?.enabled ?: true))
        },
        enabled = valid && !busy && !importing,
        modifier = Modifier.fillMaxWidth(),
    ) { Text("Guardar en este teléfono") }
    TextButton(onClick = cancel, enabled = !busy) { Text("Cancelar") }
}
