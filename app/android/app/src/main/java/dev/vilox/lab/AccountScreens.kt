package dev.vilox.lab

import android.net.Uri
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.ui.Modifier
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.launch
import org.json.JSONObject

object LabAccount {
    var token by mutableStateOf("")
        private set
    var username = ""
        private set

    fun clear() { token = ""; username = "" }
    fun accept(body: JSONObject) {
        val next = body.getString("token")
        val user = body.getString("username")
        require(next.isNotEmpty() && user.isNotEmpty())
        username = user; token = next
    }
}

private data class AccountDetails(val displayName: String, val tier: String, val badge: String?)

/** Business subpages reuse the login form and the common Lab network client. */
@Composable
fun AccountScreen(route: String) {
    var loaded by remember { mutableStateOf<AccountDetails?>(null) }
    var error by remember { mutableStateOf<String?>(null) }
    var query by remember { mutableStateOf("") }
    var items by remember { mutableStateOf<List<String>?>(null) }
    var busy by remember { mutableStateOf(false) }
    val scope = rememberCoroutineScope()

    suspend fun load(path: String) {
        loaded = null; items = null; error = null; busy = true
        try {
            val (code, text) = Net.get(path, token = LabAccount.token)
            if (code != 200) { error = "HTTP $code"; return }
            val body = JSONObject(text)
            if (route == "search") {
                val results = body.getJSONArray("items")
                items = (0 until results.length()).map { results.getString(it) }
            } else {
                val name = body.get("displayName") as String
                val tier = body.get("tier") as String
                val badge = if (route == "profile") body.get("badge") as String else null
                require(name.isNotEmpty() && tier.isNotEmpty() && badge != "")
                loaded = AccountDetails(name, tier, badge)
            }
        } catch (cancelled: CancellationException) { throw cancelled }
        catch (failure: Exception) { error = "Network error" }
        finally { busy = false }
    }

    LaunchedEffect(Unit) {
        if (route == "account") load("/api/account")
        if (route == "profile") load("/api/profile")
    }
    Column(Modifier.fillMaxSize()) {
        if (busy) CircularProgressIndicator(Modifier.id("lab-account-loading"))
        if (LabAccount.token.isEmpty()) {
            Text("Authentication required", Modifier.id("lab-account-unauthenticated"))
            Button(onClick = { LabState.push("login") }, Modifier.id("lab-account-login")) { Text("Log in") }
        } else if (route == "search") {
            OutlinedTextField(query, { query = it }, Modifier.fillMaxWidth().id("lab-search-query"),
                label = { Text("Search") }, singleLine = true)
            Button(onClick = { scope.launch { load("/api/search?q=" + Uri.encode(query)) } },
                enabled = !busy, modifier = Modifier.id("lab-search-submit")) { Text("Search") }
            items?.let { results ->
                Text("Results: ${results.size}", Modifier.id("lab-search-count"))
                Column(Modifier.weight(1f).verticalScroll(rememberScrollState()).id("lab-search-results")) {
                    results.forEachIndexed { index, value -> Text(value, Modifier.id("lab-search-item-$index")) }
                }
            }
        } else {
            loaded?.let { details ->
                Text("Hello, ${details.displayName}", Modifier.id("lab-account-name"))
                Text("Tier: ${details.tier}", Modifier.id("lab-account-tier"))
                details.badge?.let { Text(it, Modifier.id("lab-profile-badge")) }
            }
            if (route == "account") {
                Button(onClick = { LabState.push("profile") }, Modifier.id("lab-account-profile")) { Text("Profile") }
                Button(onClick = { LabState.push("search") }, Modifier.id("lab-account-search")) { Text("Search") }
                Button(onClick = {
                    scope.launch {
                        error = null; busy = true
                        try {
                            val (code, _) = Net.post("/api/logout", "{}", LabAccount.token)
                            if (code == 200) { LabAccount.clear(); LabState.replaceWith("login") }
                            else error = "HTTP $code"
                        } catch (cancelled: CancellationException) { throw cancelled }
                        catch (failure: Exception) { error = "Network error" }
                        finally { busy = false }
                    }
                }, enabled = !busy, modifier = Modifier.id("lab-account-logout")) { Text("Log out") }
            }
        }
        error?.let { Text(it, Modifier.id("lab-account-error")) }
    }
}
