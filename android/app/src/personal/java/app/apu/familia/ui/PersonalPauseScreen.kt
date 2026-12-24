package app.apu.familia.ui

import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.Canvas
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.*
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.geometry.CornerRadius
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.StrokeCap
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp

@Composable
internal fun PersonalPauseScreen(name: String, reason: String, home: () -> Unit, end: () -> Unit) {
    val colors = MaterialTheme.colorScheme
    Surface(Modifier.fillMaxSize(), color = colors.surface) {
        BoxWithConstraints(Modifier.fillMaxSize().safeDrawingPadding(), contentAlignment = Alignment.Center) {
            if (maxWidth >= 560.dp && maxHeight < 480.dp) {
                // A short landscape window must keep the exits independent of the reason's length.
                Row(
                    Modifier.widthIn(max = 840.dp).fillMaxWidth().padding(horizontal = 24.dp),
                    horizontalArrangement = Arrangement.spacedBy(28.dp),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    Column(
                        Modifier.weight(1.25f).verticalScroll(rememberScrollState()).padding(vertical = 16.dp),
                        verticalArrangement = Arrangement.spacedBy(10.dp),
                    ) { PauseDetails(name, reason, compact = true) }
                    Column(
                        Modifier.weight(1f).verticalScroll(rememberScrollState()).padding(vertical = 16.dp),
                        verticalArrangement = Arrangement.spacedBy(16.dp),
                    ) { PauseActions(home, end) }
                }
            } else {
                Column(
                    Modifier.widthIn(max = 480.dp).fillMaxWidth().verticalScroll(rememberScrollState())
                        .padding(horizontal = 28.dp, vertical = 24.dp),
                    verticalArrangement = Arrangement.spacedBy(16.dp),
                ) {
                    PauseDetails(name, reason, compact = false)
                    PauseActions(home, end)
                }
            }
        }
    }
}

@Composable
private fun PauseDetails(name: String, reason: String, compact: Boolean) {
    val colors = MaterialTheme.colorScheme
    Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(12.dp)) {
        Canvas(Modifier.size(44.dp)) {
            val r = size.minDimension / 2
            drawCircle(colors.primary)
            drawArc(colors.secondaryContainer, -90f, 105f, false, Offset(2.dp.toPx(), 2.dp.toPx()),
                Size(size.width - 4.dp.toPx(), size.height - 4.dp.toPx()),
                style = Stroke(2.dp.toPx(), cap = StrokeCap.Round))
            for (x in listOf(.65f, 1.15f)) {
                drawRoundRect(colors.onPrimary, Offset(r * x, r * .6f), Size(r * .2f, r * .8f),
                    CornerRadius(1.dp.toPx()))
            }
        }
        Text("APU PERSONAL", fontFamily = condensed, fontSize = 18.sp, letterSpacing = 1.5.sp,
            color = colors.primary)
    }
    HorizontalDivider()
    Text(
        "Aplicación en pausa", Modifier.semantics { heading() },
        style = if (compact) MaterialTheme.typography.headlineSmall else MaterialTheme.typography.headlineLarge,
    )
    Text(name, style = MaterialTheme.typography.titleLarge, maxLines = 2, overflow = TextOverflow.Ellipsis)
    Text(reason, style = MaterialTheme.typography.bodyLarge)
}

@Composable
private fun PauseActions(home: () -> Unit, end: () -> Unit) {
    val colors = MaterialTheme.colorScheme
    Button(onClick = home, modifier = Modifier.fillMaxWidth().heightIn(min = 52.dp)) {
        Text("Volver al inicio", textAlign = TextAlign.Center)
    }
    OutlinedButton(
        onClick = end,
        modifier = Modifier.fillMaxWidth().heightIn(min = 52.dp),
        border = BorderStroke(1.dp, colors.outline),
    ) {
        Text("Detener y liberar", textAlign = TextAlign.Center)
    }
    Text("Si detienes la sesión, se quitarán todas las pausas de APU.",
        style = MaterialTheme.typography.bodyMedium, color = colors.onSurfaceVariant)
}
