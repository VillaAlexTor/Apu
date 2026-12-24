package app.apu.familia.ui

import androidx.compose.foundation.isSystemInDarkTheme
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Shapes
import androidx.compose.material3.Typography
import androidx.compose.material3.darkColorScheme
import androidx.compose.material3.lightColorScheme
import androidx.compose.runtime.Composable
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.font.Font
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import app.apu.familia.R

private val paper = lightColorScheme(
    primary = Color(0xFF203B35), onPrimary = Color(0xFFFAF5E9),
    primaryContainer = Color(0xFFDCE8DA), onPrimaryContainer = Color(0xFF142A26),
    secondary = Color(0xFF386269), secondaryContainer = Color(0xFFE1B84B),
    onSecondaryContainer = Color(0xFF142A26), tertiary = Color(0xFF93432C),
    background = Color(0xFFFAF5E9), onBackground = Color(0xFF142A26),
    surface = Color(0xFFFAF5E9), onSurface = Color(0xFF142A26),
    surfaceContainer = Color(0xFFF3EBD8), surfaceContainerHigh = Color(0xFFF3EBD8),
    onSurfaceVariant = Color(0xFF465D55), outline = Color(0xFF62766E),
    outlineVariant = Color(0xFF78867C), error = Color(0xFF9F382B),
)

private val night = darkColorScheme(
    primary = Color(0xFFB4DDC9), onPrimary = Color(0xFF10372A),
    primaryContainer = Color(0xFF204D3F), onPrimaryContainer = Color(0xFFD6F5E4),
    secondary = Color(0xFFA5D8DF), secondaryContainer = Color(0xFFE1B84B),
    onSecondaryContainer = Color(0xFF142A26), tertiary = Color(0xFFFFB6A3),
    background = Color(0xFF112621), onBackground = Color(0xFFF8F0DD),
    surface = Color(0xFF112621), onSurface = Color(0xFFF8F0DD),
    surfaceContainer = Color(0xFF1C332C), surfaceContainerHigh = Color(0xFF253E36),
    onSurfaceVariant = Color(0xFFC1CFC4), outline = Color(0xFF92A89D),
    outlineVariant = Color(0xFF79988A), error = Color(0xFFFFB4A8),
)

private val archivo = FontFamily(Font(R.font.archivo))
internal val condensed = FontFamily(Font(R.font.barlow_condensed_bold, FontWeight.Bold))
private val fonts = Typography().run {
    copy(
        headlineLarge = headlineLarge.copy(fontFamily = archivo, fontWeight = FontWeight.Bold, letterSpacing = (-0.8).sp),
        headlineSmall = headlineSmall.copy(fontFamily = archivo, fontWeight = FontWeight.Bold),
        titleLarge = titleLarge.copy(fontFamily = archivo, fontWeight = FontWeight.SemiBold),
        titleMedium = titleMedium.copy(fontFamily = archivo, fontWeight = FontWeight.SemiBold),
        bodyLarge = bodyLarge.copy(fontFamily = archivo, letterSpacing = 0.sp),
        bodyMedium = bodyMedium.copy(fontFamily = archivo, letterSpacing = 0.sp),
        labelLarge = labelLarge.copy(fontFamily = archivo, fontSize = 16.sp, fontWeight = FontWeight.SemiBold),
    )
}

internal fun apuColors(dark: Boolean) = if (dark) night else paper

@Composable
fun ApuTheme(content: @Composable () -> Unit) {
    MaterialTheme(
        colorScheme = apuColors(isSystemInDarkTheme()),
        shapes = Shapes(small = RoundedCornerShape(6.dp), medium = RoundedCornerShape(10.dp)),
        typography = fonts,
        content = content,
    )
}
