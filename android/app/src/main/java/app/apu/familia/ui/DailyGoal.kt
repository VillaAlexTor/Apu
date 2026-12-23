package app.apu.familia.ui

import androidx.compose.foundation.layout.*
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.unit.dp
import app.apu.familia.usage.goalMinutes

@Composable
internal fun DailyGoalEditor(minutes: Int?, enabled: Boolean, save: (Int?) -> Unit) {
    var editing by remember(minutes) { mutableStateOf(false) }
    var input by remember(minutes) { mutableStateOf(minutes?.toString().orEmpty()) }
    if (!editing) {
        TextButton(
            onClick = { editing = true },
            enabled = enabled,
            contentPadding = PaddingValues(horizontal = 0.dp),
        ) {
            Text(if (minutes == null) "Definir una meta diaria" else "Meta diaria de ${duration(minutes)} · Editar")
        }
        return
    }

    Column(Modifier.fillMaxWidth(), verticalArrangement = Arrangement.spacedBy(8.dp)) {
        Text("Meta diaria", style = MaterialTheme.typography.titleMedium)
        Text("Solo tú la ves en las vistas previas de hoy. No bloquea aplicaciones ni se comparte con la familia.")
        val value = goalMinutes(input)
        OutlinedTextField(
            value = input,
            onValueChange = { text -> if (text.length <= 4 && text.all { it in '0'..'9' }) input = text },
            label = { Text("Minutos al día") },
            keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Number),
            supportingText = { Text(value?.let(::duration) ?: "Elige entre 1 y 1440 minutos.") },
            isError = input.isNotEmpty() && value == null,
            singleLine = true,
            enabled = enabled,
            modifier = Modifier.fillMaxWidth(),
        )
        OutlinedButton(
            onClick = { if (value != null) { save(value); editing = false } },
            enabled = enabled && value != null, modifier = Modifier.fillMaxWidth(),
        ) { Text("Guardar meta") }
        Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.SpaceBetween) {
            TextButton(onClick = { input = minutes?.toString().orEmpty(); editing = false }) { Text("Cancelar") }
            if (minutes != null) {
                TextButton(onClick = { save(null); editing = false }, enabled = enabled) { Text("Quitar meta") }
            }
        }
    }
}

@Composable
internal fun GoalComparison(goal: Int, observed: Int, partial: Boolean) {
    val difference = goal - observed
    val message = when {
        difference < 0 -> "Superaste tu meta de ${duration(goal)} por ${duration(-difference)}."
        difference == 0 -> "Alcanzaste tu meta de ${duration(goal)}."
        partial -> "El registro es parcial. Tu meta es de ${duration(goal)}."
        else -> "Faltan ${duration(difference)} para tu meta de ${duration(goal)}."
    }
    Text("$message Solo lo ves tú.", style = MaterialTheme.typography.bodyMedium)
}
