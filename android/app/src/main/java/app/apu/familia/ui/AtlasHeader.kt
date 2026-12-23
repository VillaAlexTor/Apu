package app.apu.familia.ui

import androidx.compose.foundation.Canvas
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.Path
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.graphics.drawscope.clipRect
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import kotlin.math.cos
import kotlin.math.sin

@Composable
internal fun AtlasHeader() {
    val colors = MaterialTheme.colorScheme
    Box(Modifier.fillMaxWidth().heightIn(min = 104.dp), contentAlignment = Alignment.CenterStart) {
        Canvas(Modifier.matchParentSize()) {
            val mark = Offset(size.width * .79f, size.height * .49f)
            clipRect(left = size.width * .42f) {
                repeat(11) { index ->
                    val path = Path()
                    val scale = (12f + index * 8f).dp.toPx()
                    for (i in 0..128) {
                        val angle = i * Math.PI.toFloat() / 64f
                        val r = scale * (1 + .16f * cos(3 * angle) + .09f * sin(5 * angle + index * .22f))
                        val x = mark.x + r * 1.34f * cos(angle) - r * .48f * sin(angle)
                        val y = mark.y + r * .83f * sin(angle)
                        if (i == 0) path.moveTo(x, y) else path.lineTo(x, y)
                    }
                    path.close()
                    drawPath(path, colors.secondary.copy(alpha = if (index % 4 == 0) .48f else .25f), style = Stroke(.9.dp.toPx()))
                }
                drawCircle(colors.secondaryContainer, 7.dp.toPx(), mark)
                drawCircle(colors.onSecondaryContainer, 3.dp.toPx(), mark)
                drawCircle(colors.onSecondaryContainer, 7.dp.toPx(), mark, style = Stroke(1.dp.toPx()))
            }
        }
        Column(Modifier.padding(horizontal = 24.dp, vertical = 16.dp)) {
            Text("APU", fontFamily = condensed, fontWeight = FontWeight.Bold, fontSize = 40.sp,
                lineHeight = 42.sp, color = colors.primary)
            Canvas(Modifier.size(62.dp, 5.dp)) {
                drawPath(Path().apply {
                    moveTo(0f, 0f)
                    lineTo(size.width, 0f)
                    lineTo(size.width - size.height, size.height)
                    lineTo(0f, size.height)
                    close()
                }, colors.secondaryContainer)
            }
        }
        HorizontalDivider(Modifier.align(Alignment.BottomCenter))
    }
}
