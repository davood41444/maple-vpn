package org.maplevpn.app.ui

import android.content.ClipboardManager
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.unit.dp
import androidx.core.content.getSystemService
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import org.maplevpn.app.Phase
import org.maplevpn.app.Store
import org.maplevpn.app.Subscription
import vpn.maple.mobile.Mobile

/** Asks for the personal link: on first use, and when the user wants another one. */
@Composable
fun Welcome(offered: String, onLanguage: (String) -> Unit, onBack: (() -> Unit)?, onDone: () -> Unit) {
    val w = LocalWords.current
    val mood = paper()
    val context = LocalContext.current
    val scope = rememberCoroutineScope()
    var text by rememberSaveable { mutableStateOf(offered) }
    var problem by remember { mutableStateOf("") }
    var busy by remember { mutableStateOf(false) }

    fun check() {
        if (busy) return
        val link = runCatching { Mobile.parseLink(text) }.getOrNull()
        if (link == null) {
            problem = "bad"
            return
        }
        busy = true
        problem = ""
        scope.launch {
            val failed = withContext(Dispatchers.IO) { runCatching { Subscription.fetch(link) }.exceptionOrNull()?.message }
            busy = false
            if (failed == null) {
                Store.link = link
                onDone()
            } else {
                problem = failed
            }
        }
    }

    LaunchedEffect(offered) {
        if (offered.isNotEmpty()) {
            text = offered
            check()
        }
    }
    Page(if (onBack == null) "Maple VPN" else w.changeLink, mood, onBack) {
        if (onBack == null) {
            // the first thing a new user sees: whose app this is, and in which language it speaks
            Choice(listOf("fa" to "فارسی", "en" to "English"), Store.language, mood, onLanguage)
            Leaf(mood, Phase.Off, emptyList(), false, w.next, w.off, Modifier.align(Alignment.CenterHorizontally).padding(top = 26.dp, bottom = 14.dp).size(190.dp), null)
        }
        Say(w.welcome, Type.title, mood.text, Modifier.padding(bottom = 4.dp))
        Say(w.welcomeHint, Type.body, mood.soft, Modifier.padding(bottom = 16.dp))
        Field(text, "https://", mood, { text = it; problem = "" }, link = true, options = KeyboardOptions(keyboardType = KeyboardType.Uri, autoCorrectEnabled = false))
        if (problem.isNotEmpty()) Say(w.problem(problem), Type.body, Alert, Modifier.padding(top = 12.dp))
        Row(Modifier.fillMaxWidth().padding(top = 16.dp), Arrangement.spacedBy(12.dp)) {
            Button(w.paste, mood.plate, mood.text, Modifier.weight(1f), Lines.paste, enabled = !busy) {
                val clip = context.getSystemService<ClipboardManager>()?.primaryClip
                if (clip != null && clip.itemCount > 0) {
                    text = clip.getItemAt(0).coerceToText(context).toString().trim()
                    check()
                }
            }
            Button(if (busy) w.checking else w.next, Teal, Color.White, Modifier.weight(1.3f), enabled = !busy && text.isNotBlank()) { check() }
        }
    }
}
