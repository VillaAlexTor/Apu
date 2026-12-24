package app.apu.familia.ui

import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.luminance
import java.io.File
import javax.xml.parsers.DocumentBuilderFactory
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test

class ThemeContrastTest {
    private fun readable(ink: Color, background: Color, minimum: Float = 4.5f) {
        val a = ink.luminance() + 0.05f
        val b = background.luminance() + 0.05f
        val ratio = maxOf(a, b) / minOf(a, b)
        assertTrue("$ink on $background has contrast $ratio, expected at least $minimum", ratio >= minimum)
    }

    private fun checkPalette(dark: Boolean) = with(apuColors(dark)) {
        for (base in listOf(surface, surfaceContainer, surfaceContainerHigh)) {
            for (ink in listOf(onSurface, onSurfaceVariant, primary, secondary, error)) readable(ink, base)
            readable(outline, base, 3f)
            readable(outlineVariant, base, 3f)
        }
        readable(onPrimary, primary)
        readable(onPrimaryContainer, primaryContainer)
        readable(onSecondaryContainer, secondaryContainer)
    }

    // The activity behind the non-focusable pause controls system bar appearance.
    // Verify both resources even on CI runners without a graphical emulator.
    private fun checkReadingTheme(dark: Boolean) {
        val folder = if (dark) "values-night" else "values"
        val resource = File("../fixture/src/main/res/$folder/styles.xml")
        val parser = DocumentBuilderFactory.newInstance().apply {
            setFeature("http://apache.org/xml/features/disallow-doctype-decl", true)
        }.newDocumentBuilder()
        val nodes = parser.parse(resource).getElementsByTagName("item")
        val items = (0 until nodes.length).associate { i ->
            val node = nodes.item(i)
            node.attributes.getNamedItem("name").nodeValue to node.textContent.trim()
        }
        val colors = apuColors(dark)
        for (field in listOf("windowBackground", "navigationBarColor", "statusBarColor")) {
            val hex = items.getValue("android:$field").removePrefix("#")
            assertEquals(field, colors.surface, Color(0xff000000L or hex.toLong(16)))
        }
        for (bar in listOf("Status", "Navigation")) {
            assertEquals("$folder $bar", (!dark).toString(), items.getValue("android:windowLight${bar}Bar"))
        }
    }

    @Test fun darkPauseAndControls() = checkPalette(true)
    @Test fun lightPauseAndControls() = checkPalette(false)
    @Test fun darkReadingBars() = checkReadingTheme(true)
    @Test fun lightReadingBars() = checkReadingTheme(false)
}
