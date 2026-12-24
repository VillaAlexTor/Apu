package app.apu.familia.ui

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
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp

@Composable
internal fun PersonalPauseScreen(name: String, reason: String, home: () -> Unit, end: () -> Unit) {
    val colors = MaterialTheme.colorScheme
    Surface(Modifier.fillMaxSize(), color = colors.surface) {
        Box(Modifier.fillMaxSize().safeDrawingPadding(), contentAlignment = Alignment.Center) {
            Column(
                Modifier.widthIn(max = 480.dp).fillMaxWidth().verticalScroll(rememberScrollState())
                    .padding(horizontal = 28.dp, vertical = 24.dp),
                verticalArrangement = Arrangement.spacedBy(16.dp),
            ) {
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
                Text("Aplicación en pausa", Modifier.semantics { heading() }, style = MaterialTheme.typography.headlineLarge)
                Text(name, style = MaterialTheme.typography.titleLarge, maxLines = 2, overflow = TextOverflow.Ellipsis)
                Text(reason, style = MaterialTheme.typography.bodyLarge)
                Button(onClick = home, modifier = Modifier.fillMaxWidth().heightIn(min = 52.dp)) {
                    Text("Volver al inicio")
                }
                OutlinedButton(onClick = end, modifier = Modifier.fillMaxWidth().heightIn(min = 52.dp)) {
                    Text("Detener y liberar")
                }
                Text("Si detienes la sesión, se quitarán todas las pausas de APU.",
                    style = MaterialTheme.typography.bodyMedium, color = colors.onSurfaceVariant)
            }
        }
    }
}
