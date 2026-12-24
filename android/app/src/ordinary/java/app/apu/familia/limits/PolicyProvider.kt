package app.apu.familia.limits

import android.content.Context

// Neither ordinary build contains an administrator or a suspension adapter.
internal fun platformPolicy(@Suppress("UNUSED_PARAMETER") context: Context): SuspensionPolicy? = null
internal fun platformPhone(@Suppress("UNUSED_PARAMETER") context: Context): PersonalMode? = null
