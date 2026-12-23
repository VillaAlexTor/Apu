package app.apu.familia

import android.os.Bundle
import android.view.WindowManager
import androidx.activity.ComponentActivity
import androidx.activity.compose.setContent
import androidx.activity.enableEdgeToEdge
import androidx.activity.viewModels
import androidx.compose.runtime.getValue
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import app.apu.familia.pairing.PairingViewModel
import app.apu.familia.pairing.Stage
import app.apu.familia.ui.ApuTheme
import app.apu.familia.ui.PairingScreen
import dagger.hilt.android.AndroidEntryPoint

@AndroidEntryPoint
class MainActivity : ComponentActivity() {
    private val pairing by viewModels<PairingViewModel>()

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        enableEdgeToEdge()
        if (!BuildConfig.DEBUG) window.addFlags(WindowManager.LayoutParams.FLAG_SECURE)
        setContent {
            ApuTheme {
                val state by pairing.ui.collectAsStateWithLifecycle()
                PairingScreen(state, pairing)
            }
        }
    }

    override fun onStart() {
        super.onStart()
        if (pairing.ui.value.stage == Stage.Linked) pairing.refresh()
    }
}
