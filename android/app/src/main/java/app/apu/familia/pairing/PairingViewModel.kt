package app.apu.familia.pairing

import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import dagger.hilt.android.lifecycle.HiltViewModel
import java.io.IOException
import javax.inject.Inject
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.launch

enum class Stage { Checking, Code, Review, Linked, Unverified }

class PairingState(
    val stage: Stage = Stage.Checking,
    val code: String = "",
    val offer: Offer? = null,
    val alias: String = "",
    val accepted: Boolean = false,
    val link: Link? = null,
    val busy: Boolean = false,
    val problem: Problem? = null,
) {
    val canForget: Boolean get() = stage == Stage.Unverified &&
        (problem == Problem.Denied || problem == Problem.MissingKey)

    fun editing(
        code: String = this.code,
        alias: String = this.alias,
        accepted: Boolean = this.accepted,
        busy: Boolean = false,
        problem: Problem? = null,
    ) = PairingState(stage, code, offer, alias, accepted, link, busy, problem)
}

@HiltViewModel
class PairingViewModel @Inject constructor(private val pairing: Pairing) : ViewModel() {
    private val state = MutableStateFlow(PairingState())
    val ui = state.asStateFlow()

    init { refresh() }

    fun changeCode(value: String) {
        val before = state.value
        if (before.busy || before.stage != Stage.Code) return
        val code = value.replace("-", "").replace(" ", "").trim().uppercase()
        if (code.length <= CODE_LENGTH) {
            state.value = before.editing(code = code, problem = if (
                code.length == CODE_LENGTH && normalizeCode(code) == null
            ) Problem.InvalidCode else null)
        } else state.value = before.editing(code = "", problem = Problem.InvalidCode)
    }

    fun preview() {
        val before = state.value
        if (before.stage != Stage.Code || normalizeCode(before.code) == null) return
        runAction({ error ->
            if (error == Problem.UnknownState) PairingState(Stage.Unverified, problem = error)
            else before.editing(problem = error)
        }) {
            PairingState(Stage.Review, offer = pairing.preview(before.code))
        }
    }

    fun editAlias(alias: String) {
        val before = state.value
        if (!before.busy && before.stage == Stage.Review && alias.codePointCount(0, alias.length) <= 80) {
            state.value = before.editing(alias = alias)
        }
    }

    fun consent(value: Boolean) {
        val before = state.value
        if (!before.busy && before.stage == Stage.Review) state.value = before.editing(accepted = value)
    }

    fun back() {
        if (!state.value.busy && state.value.stage == Stage.Review) state.value = PairingState(Stage.Code)
    }

    fun connect() {
        val before = state.value
        val offer = before.offer ?: return
        val alias = before.alias.trim()
        if (!before.accepted || !validAlias(alias)) return
        runAction({ error ->
            when (error) {
                Problem.Alias, Problem.Consent -> before.editing(problem = error, accepted = false)
                Problem.Expired, Problem.InvalidCode, Problem.Limit, Problem.Unavailable, Problem.Wait ->
                    PairingState(Stage.Code, problem = error)
                else -> PairingState(Stage.Unverified, problem = error)
            }
        }) {
            PairingState(Stage.Linked, link = pairing.connect(offer, alias, before.accepted))
        }
    }

    fun refresh() {
        if (state.value.stage == Stage.Code || state.value.stage == Stage.Review) return
        runAction({ PairingState(Stage.Unverified, problem = it) }) {
            val current = pairing.status()
            if (current == null) PairingState(Stage.Code) else PairingState(Stage.Linked, link = current)
        }
    }

    fun disconnect() {
        val before = state.value
        if (before.stage != Stage.Linked) return
        runAction({ error ->
            if (error == Problem.Denied || error == Problem.MissingKey) PairingState(Stage.Unverified, problem = error)
            else before.editing(problem = error)
        }) {
            pairing.disconnect()
            PairingState(Stage.Code)
        }
    }

    fun forget() {
        val before = state.value
        if (!before.canForget) return
        runAction({ before.editing(problem = it) }) {
            pairing.forget()
            PairingState(Stage.Code)
        }
    }

    private fun runAction(failed: (Problem) -> PairingState, task: suspend () -> PairingState) {
        val before = state.value
        if (before.busy) return
        state.value = before.editing(busy = true)
        viewModelScope.launch {
            state.value = try {
                task()
            } catch (cancel: CancellationException) {
                throw cancel
            } catch (error: PairingFailure) {
                failed(error.problem)
            } catch (_: IOException) {
                failed(Problem.Offline)
            } catch (_: Exception) {
                failed(Problem.Service)
            }
        }
    }
}
