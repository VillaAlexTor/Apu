package app.apu.familia.limits

import android.content.Context
import android.content.Intent
import android.graphics.PixelFormat
import android.os.Build
import android.view.ViewGroup.LayoutParams.MATCH_PARENT
import android.view.WindowManager
import androidx.compose.runtime.mutableStateOf
import androidx.compose.ui.platform.ComposeView
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.LifecycleOwner
import androidx.lifecycle.LifecycleRegistry
import androidx.lifecycle.setViewTreeLifecycleOwner
import androidx.savedstate.SavedStateRegistryController
import androidx.savedstate.SavedStateRegistryOwner
import androidx.savedstate.setViewTreeSavedStateRegistryOwner
import app.apu.familia.ui.ApuTheme
import app.apu.familia.ui.PersonalPauseScreen

// A touchable, opaque surface clearly identified as APU. No key interception,
// no screen wake-up, no window above the lock screen or system navigation.
internal class PauseWindow(private val service: Context) {
    private val type = WindowManager.LayoutParams.TYPE_APPLICATION_OVERLAY
    private val context = if (Build.VERSION.SDK_INT >= 30) {
        val display = service.getSystemService(android.hardware.display.DisplayManager::class.java)
            .getDisplay(android.view.Display.DEFAULT_DISPLAY)
        service.createDisplayContext(display).createWindowContext(type, null)
    } else service
    private val manager = context.getSystemService(WindowManager::class.java)
    private var root: ComposeView? = null
    private var host: WindowHost? = null
    private val description = mutableStateOf("")
    var target: String? = null
        private set

    fun display(name: String, reason: String) {
        description.value = reason
        if (name == target && root?.isAttachedToWindow == true) return
        hide()
        val label = context.labelFor(name)
        val owner = WindowHost()
        val view = ComposeView(context).apply {
            setViewTreeLifecycleOwner(owner)
            setViewTreeSavedStateRegistryOwner(owner)
            filterTouchesWhenObscured = true
            setContent {
                ApuTheme {
                    PersonalPauseScreen(label, description.value, ::home, ::stop)
                }
            }
        }
        val params = WindowManager.LayoutParams(
            MATCH_PARENT, MATCH_PARENT, type,
            WindowManager.LayoutParams.FLAG_NOT_FOCUSABLE,
            PixelFormat.OPAQUE,
        ).apply { title = "APU Personal · Pausa" }
        host = owner
        root = view
        try {
            manager.addView(view, params)
            target = name
        } catch (error: Exception) {
            hide()
            throw error
        }
    }

    private fun home() {
        // This is an explicit tap. Only Android's home intent is allowed.
        runCatching {
            service.startActivity(Intent(Intent.ACTION_MAIN).addCategory(Intent.CATEGORY_HOME)
                .addFlags(Intent.FLAG_ACTIVITY_NEW_TASK))
        }.onFailure { stop() }
    }

    private fun stop() {
        hide()
        service.stopLimits()
    }

    fun hide() {
        val view = root ?: return
        root = null
        target = null
        try {
            if (view.parent != null) manager.removeViewImmediate(view)
        } catch (_: IllegalArgumentException) {
            // Android may have detached the window on permission revocation.
        } finally {
            view.disposeComposition()
            host?.finish()
            host = null
        }
    }
}

private class WindowHost : LifecycleOwner, SavedStateRegistryOwner {
    private val events = LifecycleRegistry(this)
    private val saved = SavedStateRegistryController.create(this)
    override val lifecycle get() = events
    override val savedStateRegistry get() = saved.savedStateRegistry
    init {
        saved.performAttach()
        saved.performRestore(null)
        events.currentState = Lifecycle.State.RESUMED
    }
    fun finish() { events.currentState = Lifecycle.State.DESTROYED }
}
