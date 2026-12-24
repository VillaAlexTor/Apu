package app.apu.familia.ui

import android.os.Build
import androidx.activity.compose.BackHandler
import androidx.compose.animation.Crossfade
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.selection.toggleable
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalFocusManager
import androidx.compose.ui.platform.LocalContext
import app.apu.familia.ApuApplication
import app.apu.familia.BuildConfig
import app.apu.familia.limits.LOCAL_LIMITS
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.*
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import app.apu.familia.pairing.*

@Composable
fun PairingScreen(state: PairingState, model: PairingViewModel) {
    val link = state.link
    val personal = BuildConfig.BUILD_TYPE == "personal" && Build.VERSION.SDK_INT >= 28
    var local by remember(state.stage) { mutableStateOf(false) }
    if (personal && local && state.stage == Stage.Code && link == null && !state.busy) {
        LimitScreen(LOCAL_LIMITS) { local = false }
        return
    }
    var reviewingUsage by remember(link?.usage?.id) { mutableStateOf(false) }
    if (reviewingUsage && state.stage == Stage.Linked && link?.usage != null) {
        UsageScreen(link, link.usage, state.busy, model::refresh) { reviewingUsage = false }
        return
    }
    BackHandler(enabled = state.stage == Stage.Review && !state.busy, onBack = model::back)
    Scaffold(contentWindowInsets = WindowInsets.safeDrawing) { insets ->
        Box(
            Modifier.fillMaxSize().padding(insets).consumeWindowInsets(insets).imePadding(),
            contentAlignment = Alignment.TopCenter,
        ) {
            Crossfade(targetState = state.stage, label = "Paso de vinculación") { stage ->
                // Keep the leaving step visible during its fade. In particular
                // it must not read fields from a different stage of the flow.
                val step = remember(stage) { mutableStateOf(state) }
                if (stage == state.stage) SideEffect { step.value = state }
                val current = if (stage == state.stage) state else step.value
                Column(
                    Modifier.widthIn(max = 540.dp).fillMaxWidth().verticalScroll(rememberScrollState()),
                ) {
                    AtlasHeader()
                    Column(
                        Modifier.fillMaxWidth().padding(horizontal = 24.dp, vertical = 28.dp),
                        verticalArrangement = Arrangement.spacedBy(16.dp),
                    ) {
                        ReleaseControls()
                        when (current.stage) {
                            Stage.Checking -> {
                                LinearProgressIndicator(Modifier.fillMaxWidth())
                                Text("Comprobando el vínculo…")
                            }
                            Stage.Code -> {
                                CodeStep(current, model)
                                if (personal && current.link == null) {
                                    HorizontalDivider()
                                    OutlinedButton(
                                        onClick = { local = true }, enabled = !current.busy,
                                        modifier = Modifier.fillMaxWidth().heightIn(min = 52.dp),
                                    ) { Text("Usar límites sin vincular") }
                                    Text("Las reglas personales se guardan aparte en este teléfono. Vincular una familia detendrá la sesión local.",
                                        style = MaterialTheme.typography.bodyMedium)
                                }
                            }
                            Stage.Review -> ReviewStep(current, model)
                            Stage.Linked -> LinkedStep(current, model) { reviewingUsage = true }
                            Stage.Unverified -> UnverifiedStep(current, model)
                        }
                    }
                }
            }
        }
    }
}

@Composable
private fun Title(text: String) {
    Text(text, style = MaterialTheme.typography.headlineLarge, modifier = Modifier.semantics { heading() })
}

@Composable
private fun Details(family: String, organization: String) {
    Column(Modifier.fillMaxWidth(), verticalArrangement = Arrangement.spacedBy(4.dp)) {
        Text("Familia", style = MaterialTheme.typography.bodyMedium, color = MaterialTheme.colorScheme.onSurfaceVariant)
        Text(family, style = MaterialTheme.typography.titleLarge)
        Spacer(Modifier.height(4.dp))
        Text("Organización", style = MaterialTheme.typography.bodyMedium, color = MaterialTheme.colorScheme.onSurfaceVariant)
        Text(organization, style = MaterialTheme.typography.titleMedium)
    }
    HorizontalDivider()
}

@Composable
private fun PrimaryAction(text: String, busy: Boolean, enabled: Boolean = true, action: () -> Unit) {
    val focus = LocalFocusManager.current
    Button(
        onClick = { focus.clearFocus(); action() },
        enabled = enabled && !busy,
        modifier = Modifier.fillMaxWidth().heightIn(min = 52.dp),
        shape = MaterialTheme.shapes.medium,
    ) {
        if (busy) {
            CircularProgressIndicator(Modifier.size(20.dp), strokeWidth = 2.dp, color = MaterialTheme.colorScheme.primary)
            Spacer(Modifier.width(12.dp))
        }
        Text(if (busy) "Un momento…" else text)
    }
}

private object CodeGroups : VisualTransformation {
    override fun filter(text: AnnotatedString): TransformedText {
        val display = text.text.chunked(4).joinToString(" ")
        return TransformedText(AnnotatedString(display), object : OffsetMapping {
            override fun originalToTransformed(offset: Int) = (offset + offset / 4).coerceAtMost(display.length)
            override fun transformedToOriginal(offset: Int) = (offset - offset / 5).coerceAtMost(text.length)
        })
    }
}

@Composable
private fun CodeStep(state: PairingState, model: PairingViewModel) {
    val ready = normalizeCode(state.code) != null
    val focus = LocalFocusManager.current
    Title("Vincula este teléfono")
    Text("Pide a tu tutor el código de 16 caracteres que aparece en el panel de APU.")
    OutlinedTextField(
        value = state.code,
        onValueChange = model::changeCode,
        label = { Text("Código de vinculación") },
        supportingText = { Text("${state.code.length} de $CODE_LENGTH caracteres") },
        textStyle = MaterialTheme.typography.titleLarge.copy(
            fontFamily = condensed, fontWeight = FontWeight.Bold, letterSpacing = 1.sp,
        ),
        visualTransformation = CodeGroups,
        singleLine = true,
        enabled = !state.busy,
        isError = state.problem == Problem.InvalidCode,
        shape = MaterialTheme.shapes.small,
        modifier = Modifier.fillMaxWidth(),
        keyboardOptions = KeyboardOptions(
            capitalization = KeyboardCapitalization.Characters,
            autoCorrectEnabled = false,
            keyboardType = KeyboardType.Ascii,
            imeAction = ImeAction.Done,
        ),
        keyboardActions = KeyboardActions(onDone = {
            focus.clearFocus()
            if (ready) model.preview()
        }),
    )
    Issue(state.problem)
    PrimaryAction("Revisar vínculo", state.busy, ready, model::preview)
    Spacer(Modifier.height(4.dp))
    HorizontalDivider()
    Text("Tú decides", style = MaterialTheme.typography.titleMedium)
    Text(
        "Primero verás quién solicita el vínculo. Este teléfono solo se vincula si lo aceptas.",
        style = MaterialTheme.typography.bodyLarge,
        color = MaterialTheme.colorScheme.onSurfaceVariant,
    )
}

@Composable
private fun ReviewStep(state: PairingState, model: PairingViewModel) {
    val offer = state.offer ?: return
    val alias = state.alias.trim()
    val valid = validAlias(alias)
    Title("Revisa el vínculo")
    Details(offer.family, offer.organization)
    Text("Los tutores asignados y la administración verán el alias, la versión de APU y la fecha de vinculación.")
    OutlinedTextField(
        value = state.alias, onValueChange = model::editAlias,
        label = { Text("Alias del teléfono") },
        placeholder = { Text("Mi teléfono") },
        supportingText = { Text("Usa un nombre corto, sin datos personales.") },
        singleLine = true, enabled = !state.busy, isError = state.alias.isNotEmpty() && !valid,
        modifier = Modifier.fillMaxWidth(), shape = MaterialTheme.shapes.small,
        keyboardOptions = KeyboardOptions(imeAction = ImeAction.Done),
    )
    Text("No se comparte tu ubicación. Puedes desvincularte aquí cuando quieras.")
    Row(
        Modifier.fillMaxWidth().heightIn(min = 48.dp).toggleable(
            value = state.accepted, enabled = !state.busy, role = Role.Checkbox, onValueChange = model::consent,
        ),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Checkbox(checked = state.accepted, onCheckedChange = null, enabled = !state.busy)
        Spacer(Modifier.width(12.dp))
        Text("Acepto vincular este teléfono a esta familia.")
    }
    Issue(state.problem)
    PrimaryAction("Vincular teléfono", state.busy, valid && state.accepted, model::connect)
    TextButton(onClick = model::back, enabled = !state.busy, modifier = Modifier.fillMaxWidth().heightIn(min = 48.dp)) {
        Text("Cancelar")
    }
}

@Composable
private fun LinkedStep(state: PairingState, model: PairingViewModel, onUsage: () -> Unit) {
    val link = state.link ?: return
    Title("Teléfono vinculado")
    Text(link.alias, style = MaterialTheme.typography.titleMedium)
    Details(link.family, link.organization)
    LocationControls(link, state.busy, model::refresh)
    if (link.usage?.run { available || hasReports || (BuildConfig.DEBUG && Build.VERSION.SDK_INT >= 28) } == true) {
        OutlinedButton(onClick = onUsage, enabled = !state.busy, modifier = Modifier.fillMaxWidth()) {
            Text("Tiempo de uso")
        }
    }
    Issue(state.problem)
    PrimaryAction("Comprobar vínculo", state.busy, action = model::refresh)
    val sharing = (LocalContext.current.applicationContext as ApuApplication).sharing
    RemoveAction(false, state.busy) {
        sharing.stop()
        model.disconnect()
    }
}

@Composable
private fun UnverifiedStep(state: PairingState, model: PairingViewModel) {
    Title("Vínculo sin verificar")
    LocationControls(null, state.busy, model::refresh)
    Issue(state.problem)
    Text("Comprueba el estado antes de solicitar otro código. No necesitas repetir la confirmación.")
    PrimaryAction("Comprobar vínculo", state.busy, action = model::refresh)
    if (state.canForget) RemoveAction(true, state.busy, model::forget)
}

@Composable
private fun RemoveAction(local: Boolean, busy: Boolean, remove: () -> Unit) {
    var confirming by remember { mutableStateOf(false) }
    val action = if (local) "Olvidar en este teléfono" else "Desvincular teléfono"
    OutlinedButton(
        onClick = { confirming = true }, enabled = !busy,
        modifier = Modifier.fillMaxWidth().heightIn(min = 52.dp),
        shape = MaterialTheme.shapes.medium,
        colors = ButtonDefaults.outlinedButtonColors(contentColor = MaterialTheme.colorScheme.error),
    ) { Text(action) }
    if (confirming) AlertDialog(
        onDismissRequest = { confirming = false },
        title = { Text(if (local) "¿Olvidar el vínculo?" else "¿Desvincular teléfono?") },
        text = {
            Text(if (local) "Se borrará la clave local. Si el vínculo sigue activo en el panel, la administración tendrá que retirarlo."
                else "El teléfono se retirará de la familia y se borrará su clave. Necesitarás otro código para volver a vincularlo.")
        },
        confirmButton = {
            TextButton(onClick = { confirming = false; remove() }) {
                Text(if (local) "Olvidar" else "Desvincular", color = MaterialTheme.colorScheme.error)
            }
        },
        dismissButton = { TextButton(onClick = { confirming = false }) { Text("Cancelar") } },
    )
}

@Composable
private fun Issue(problem: Problem?) {
    if (problem == null) return
    val message = when (problem) {
        Problem.InvalidCode -> "Revisa el código. Si ya se usó o venció, pide uno nuevo."
        Problem.Expired -> "El código venció. Pide uno nuevo y revisa la hora del teléfono."
        Problem.Consent -> "Esta versión de APU no puede confirmar el vínculo. Actualiza la aplicación."
        Problem.Alias -> "Usa entre 1 y 80 caracteres para el alias."
        Problem.Limit -> "No hay una plaza disponible. Pide a la administración que revise los dispositivos vinculados."
        Problem.Wait -> "Hay demasiados intentos. Espera cinco minutos y vuelve a intentarlo."
        Problem.Offline -> "No se pudo conectar. Revisa tu conexión e inténtalo de nuevo."
        Problem.MissingKey -> "Falta la clave de este teléfono. Pide a la administración que revise el vínculo anterior."
        Problem.Denied -> "El vínculo puede haberse retirado. Comprueba que la fecha y la hora sean correctas."
        Problem.Unavailable -> "El acceso está suspendido. Contacta con la administración."
        Problem.UnknownState -> "Hay una vinculación anterior pendiente de verificar."
        Problem.Service -> "No se pudo comprobar el estado. Vuelve a intentarlo."
    }
    Text(message, color = MaterialTheme.colorScheme.error, modifier = Modifier.semantics { liveRegion = LiveRegionMode.Polite })
}
