package dev.vilox.lab

import androidx.compose.foundation.layout.*
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalFocusManager
import androidx.compose.ui.text.input.KeyboardCapitalization
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.input.PasswordVisualTransformation
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.launch
import org.json.JSONObject
import java.security.MessageDigest

private data class SceneMenuConfig(val id: String, val title: String)

private data class SceneFieldConfig(val label: String, val isProtected: Boolean)

private data class SceneStepConfig(
    val heading: String,
    val order: List<String>,
    val primary: SceneFieldConfig,
    val aux: SceneFieldConfig,
    val submitLabel: String,
)

private data class SceneIDs(
    val loading: String,
    val root: String,
    val heading: String,
    val primary: String,
    val aux: String,
    val submit: String,
    val message: String,
    val primary2: String,
    val aux2: String,
    val done: String,
    val echo: String,
    val token: String,
)

private data class SceneMessages(val missing: String, val short: String, val unavailable: String)

private data class SceneConfig(
    val run: String,
    val suffix: String,
    val variant: Int,
    val menu: SceneMenuConfig,
    val title: String,
    val salt: String,
    val minLength: Int,
    val ids: SceneIDs,
    val steps: List<SceneStepConfig>,
    val messages: SceneMessages,
)

private fun bytesToHex(bytes: ByteArray): String =
    bytes.joinToString("") { (it.toInt() and 0xFF).toString(16).padStart(2, '0') }

fun sceneSuffix(run: String): String {
    val digest = MessageDigest.getInstance("SHA-256")
        .digest(("vilox-lab-scene:" + run).toByteArray(Charsets.UTF_8))
    return bytesToHex(digest.copyOfRange(0, 6))
}

fun sceneMenuId(suffix: String): String = "lab-nav-q-$suffix"

fun sceneMenuTitle(suffix: String): String = "Scene ${suffix.take(6)}"

private fun sceneDigest(salt: String, value: String): String {
    val digest = MessageDigest.getInstance("SHA-256")
    digest.update((salt + ":").toByteArray(Charsets.UTF_8))
    return bytesToHex(digest.digest(value.toByteArray(Charsets.UTF_8)))
}

private val publicSceneKeyboard = KeyboardOptions(
    capitalization = KeyboardCapitalization.None,
    autoCorrectEnabled = false,
)

private fun parseSceneField(json: JSONObject): SceneFieldConfig =
    SceneFieldConfig(json.getString("label"), json.getBoolean("isProtected"))

private fun parseSceneConfig(text: String): SceneConfig {
    val root = JSONObject(text)
    val menu = root.getJSONObject("menu")
    val ids = root.getJSONObject("ids")
    val messages = root.getJSONObject("messages")
    val stepsJSON = root.getJSONArray("steps")
    val steps = (0 until stepsJSON.length()).map { index ->
        val step = stepsJSON.getJSONObject(index)
        val orderJSON = step.getJSONArray("order")
        SceneStepConfig(
            heading = step.getString("heading"),
            order = (0 until orderJSON.length()).map { orderJSON.getString(it) },
            primary = parseSceneField(step.getJSONObject("primary")),
            aux = parseSceneField(step.getJSONObject("aux")),
            submitLabel = step.getString("submitLabel"),
        )
    }
    require(steps.size >= 2)
    return SceneConfig(
        run = root.getString("run"),
        suffix = root.getString("suffix"),
        variant = root.getInt("variant"),
        menu = SceneMenuConfig(menu.getString("id"), menu.getString("title")),
        title = root.getString("title"),
        salt = root.getString("salt"),
        minLength = root.getInt("minLength"),
        ids = SceneIDs(
            loading = ids.getString("loading"),
            root = ids.getString("root"),
            heading = ids.getString("heading"),
            primary = ids.getString("primary"),
            aux = ids.getString("aux"),
            submit = ids.getString("submit"),
            message = ids.getString("message"),
            primary2 = ids.getString("primary2"),
            aux2 = ids.getString("aux2"),
            done = ids.getString("done"),
            echo = ids.getString("echo"),
            token = ids.getString("token"),
        ),
        steps = steps,
        messages = SceneMessages(
            missing = messages.getString("missing"),
            short = messages.getString("short"),
            unavailable = messages.getString("unavailable"),
        ),
    )
}

@Composable
private fun SceneField(
    value: String,
    onValueChange: (String) -> Unit,
    id: String,
    label: String,
    isProtected: Boolean,
) {
    if (isProtected) {
        OutlinedTextField(
            value,
            onValueChange,
            Modifier.fillMaxWidth().id(id),
            label = { Text(label) },
            singleLine = true,
            visualTransformation = PasswordVisualTransformation(),
            keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Password),
        )
    } else {
        OutlinedTextField(
            value,
            onValueChange,
            Modifier.fillMaxWidth().id(id),
            label = { Text(label) },
            singleLine = true,
            keyboardOptions = publicSceneKeyboard,
        )
    }
}

@Composable
fun UnseenScreen() {
    val localSuffix = remember(LabConfig.run) { sceneSuffix(LabConfig.run) }
    var config by remember { mutableStateOf<SceneConfig?>(null) }
    var loadFailed by remember { mutableStateOf(false) }
    var step by remember { mutableIntStateOf(0) }
    var primary1 by remember { mutableStateOf("") }
    var aux1 by remember { mutableStateOf("") }
    var primary2 by remember { mutableStateOf("") }
    var aux2 by remember { mutableStateOf("") }
    var message by remember { mutableStateOf("") }
    var busy by remember { mutableStateOf(false) }
    var completedMessage by remember { mutableStateOf("") }
    var completedAccount by remember { mutableStateOf("") }
    var welcomeToken by remember { mutableStateOf("") }
    val focus = LocalFocusManager.current
    val scope = rememberCoroutineScope()

    LaunchedEffect(Unit) {
        try {
            val (code, text) = Net.get("/api/scene/config")
            if (code == 200) {
                config = parseSceneConfig(text)
            } else {
                loadFailed = true
            }
        } catch (cancelled: CancellationException) {
            throw cancelled
        } catch (_: Exception) {
            loadFailed = true
        }
    }

    val cfg = config
    val rootId = cfg?.ids?.root ?: "q-$localSuffix-0"
    ScrollPage(Modifier.imePadding().id(rootId)) {
        when {
            cfg == null -> {
                if (loadFailed) {
                    Text(
                        "Unavailable ${localSuffix.take(6)}",
                        Modifier.id("q-$localSuffix-5"),
                        color = MaterialTheme.colorScheme.error,
                    )
                } else {
                    CircularProgressIndicator(Modifier.id("q-$localSuffix-w"))
                }
            }
            completedMessage.isNotEmpty() -> {
                Text(completedMessage, Modifier.id(cfg.ids.done), style = MaterialTheme.typography.titleMedium)
                Text(completedAccount, Modifier.id(cfg.ids.echo))
                Text(welcomeToken, Modifier.id(cfg.ids.token))
            }
            step == 0 -> {
                val page = cfg.steps[0]
                Text(page.heading, Modifier.id(cfg.ids.heading), style = MaterialTheme.typography.titleMedium)
                if (page.order.firstOrNull() == "primary") {
                    SceneField(primary1, { primary1 = it }, cfg.ids.primary, page.primary.label, page.primary.isProtected)
                    SceneField(aux1, { aux1 = it }, cfg.ids.aux, page.aux.label, page.aux.isProtected)
                } else {
                    SceneField(aux1, { aux1 = it }, cfg.ids.aux, page.aux.label, page.aux.isProtected)
                    SceneField(primary1, { primary1 = it }, cfg.ids.primary, page.primary.label, page.primary.isProtected)
                }
                Button(
                    onClick = {
                        focus.clearFocus()
                        message = ""
                        if (primary1.isEmpty() || aux1.isEmpty()) {
                            message = cfg.messages.missing
                        } else {
                            aux1 = ""
                            primary2 = ""
                            aux2 = ""
                            step = 1
                        }
                    },
                    modifier = Modifier.fillMaxWidth().id(cfg.ids.submit),
                ) { Text(page.submitLabel) }
                if (message.isNotEmpty()) {
                    Text(message, Modifier.id(cfg.ids.message), color = MaterialTheme.colorScheme.error)
                }
            }
            else -> {
                val page = cfg.steps[1]
                Text(page.heading, Modifier.id(cfg.ids.heading), style = MaterialTheme.typography.titleMedium)
                if (page.order.firstOrNull() == "primary") {
                    SceneField(primary2, { primary2 = it }, cfg.ids.primary2, page.primary.label, page.primary.isProtected)
                    SceneField(aux2, { aux2 = it }, cfg.ids.aux2, page.aux.label, page.aux.isProtected)
                } else {
                    SceneField(aux2, { aux2 = it }, cfg.ids.aux2, page.aux.label, page.aux.isProtected)
                    SceneField(primary2, { primary2 = it }, cfg.ids.primary2, page.primary.label, page.primary.isProtected)
                }
                Button(
                    enabled = !busy,
                    onClick = {
                        if (!busy) {
                            focus.clearFocus()
                            message = ""
                            if (primary2.isEmpty()) {
                                message = cfg.messages.missing
                            } else if (primary2.length < cfg.minLength) {
                                message = cfg.messages.short
                            } else {
                                val digest = sceneDigest(cfg.salt, primary2)
                                val reference = primary1
                                primary2 = ""
                                aux2 = ""
                                busy = true
                                scope.launch {
                                    try {
                                        val body = JSONObject()
                                            .put("page", cfg.suffix)
                                            .put("ref", reference)
                                            .put("digest", digest)
                                            .toString()
                                        val (code, text) = Net.post("/api/scene/submit", body)
                                        val reply = if (text.isNotEmpty()) {
                                            runCatching { JSONObject(text) }.getOrNull()
                                        } else {
                                            null
                                        }
                                        if (code == 200) {
                                            val token = reply?.optString("welcomeToken").orEmpty()
                                            val account = reply?.optString("account").orEmpty()
                                            val done = reply?.optString("message").orEmpty()
                                            if (reply?.optBoolean("ok") == true &&
                                                token.isNotEmpty() && account.isNotEmpty() && done.isNotEmpty()) {
                                                completedMessage = done
                                                completedAccount = account
                                                welcomeToken = token
                                                message = ""
                                            } else {
                                                message = cfg.messages.unavailable
                                            }
                                        } else if (code == 401 || code == 409) {
                                            message = reply?.optString("message").orEmpty()
                                                .ifEmpty { cfg.messages.unavailable }
                                        } else {
                                            message = cfg.messages.unavailable
                                        }
                                    } catch (cancelled: CancellationException) {
                                        throw cancelled
                                    } catch (_: Exception) {
                                        message = cfg.messages.unavailable
                                    } finally {
                                        busy = false
                                    }
                                }
                            }
                        }
                    },
                    modifier = Modifier.fillMaxWidth().id(cfg.ids.submit),
                ) { Text(page.submitLabel) }
                if (message.isNotEmpty()) {
                    Text(message, Modifier.id(cfg.ids.message), color = MaterialTheme.colorScheme.error)
                }
            }
        }
    }
}
