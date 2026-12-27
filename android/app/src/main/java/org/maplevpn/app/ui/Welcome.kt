package org.maplevpn.app.ui

import android.content.ClipboardManager
import android.net.Uri
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.PickVisualMediaRequest
import androidx.activity.result.contract.ActivityResultContracts.PickVisualMedia
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.IntrinsicSize
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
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
import org.maplevpn.app.LANGUAGES
import org.maplevpn.app.Phase
import org.maplevpn.app.Pictures
import org.maplevpn.app.Servers
import org.maplevpn.app.Store
import vpn.maple.mobile.Mobile

/**
 * Asks for the personal link, as text or as a QR code: on first use, and when the user wants another one.
 * [offered] is a link that came from the camera or from another app, [picture] a picture from another app.
 */
@Composable
fun Welcome(offered: String, picture: Uri?, onLanguage: (String) -> Unit, onScan: () -> Unit, onBack: (() -> Unit)?, onDone: () -> Unit) {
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
            val failed = withContext(Dispatchers.IO) { runCatching { Servers.use(link, cached = false) }.exceptionOrNull()?.message }
            busy = false
            if (failed == null) {
                onDone()
            } else {
                problem = failed
            }
        }
    }

    /** [sure]: this link may take the place of the one in use without another question. */
    fun read(picture: Uri, sure: Boolean) {
        if (busy) return
        busy = true
        problem = ""
        scope.launch {
            val answer = withContext(Dispatchers.IO) { runCatching { Pictures.link(context, picture) } }
            busy = false
            answer.fold({ text = it; if (sure) check() }, { problem = it.message.orEmpty() })
        }
    }

    val choose = rememberLauncherForActivityResult(PickVisualMedia()) { if (it != null) read(it, true) }

    LaunchedEffect(offered, picture) {
        if (offered.isNotEmpty()) {
            text = offered
            check()
        } else if (picture != null) {
            read(picture, onBack == null) // any app can send one
        }
    }
    Page(if (onBack == null) "Maple VPN" else w.addServer, mood, onBack) {
        if (onBack == null) {
            // the first thing a new user sees: whose app this is, and in which language it speaks
            Choice(LANGUAGES, Store.language, mood, onChoose = onLanguage)
            Leaf(mood, Phase.Off, emptyList(), false, w.next, w.off, Modifier.align(Alignment.CenterHorizontally).padding(top = 26.dp, bottom = 14.dp).size(190.dp), null)
        }
        if (onBack == null) Say(w.welcome, Type.title, mood.text, Modifier.padding(bottom = 4.dp))
        Say(if (onBack == null) w.welcomeHint else w.addHint, Type.body, mood.soft, Modifier.padding(bottom = 16.dp))
        Field(text, "https://", mood, { text = it; problem = "" }, link = true, options = KeyboardOptions(keyboardType = KeyboardType.Uri, autoCorrectEnabled = false))
        if (problem.isNotEmpty()) Say(w.problem(problem), Type.body, mood.alert, Modifier.padding(top = 12.dp))
        Row(Modifier.fillMaxWidth().padding(top = 16.dp).height(IntrinsicSize.Max), Arrangement.spacedBy(12.dp)) {
            Button(w.paste, mood.plate, mood.text, Modifier.weight(1f).fillMaxHeight(), Lines.paste, enabled = !busy) {
                val clip = context.getSystemService<ClipboardManager>()?.primaryClip
                if (clip != null && clip.itemCount > 0) {
                    text = clip.getItemAt(0).coerceToText(context).toString().trim()
                    check()
                }
            }
            Button(if (busy) w.checking else w.next, Teal, Color.White, Modifier.weight(1.3f).fillMaxHeight(), enabled = !busy && text.isNotBlank()) { check() }
        }
        Row(Modifier.fillMaxWidth().padding(top = 12.dp).height(IntrinsicSize.Max), Arrangement.spacedBy(12.dp)) {
            Button(w.scan, mood.plate, mood.text, Modifier.weight(1f).fillMaxHeight(), Lines.scan, enabled = !busy, onClick = onScan)
            Button(w.picture, mood.plate, mood.text, Modifier.weight(1f).fillMaxHeight(), Lines.picture, enabled = !busy) {
                runCatching { choose.launch(PickVisualMediaRequest(PickVisualMedia.ImageOnly)) }.onFailure { problem = "code" }
            }
        }
    }
}
