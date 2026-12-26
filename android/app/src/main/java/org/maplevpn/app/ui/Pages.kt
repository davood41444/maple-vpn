package org.maplevpn.app.ui

import android.content.Intent
import android.net.Uri
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.selection.toggleable
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.Icon
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.produceState
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.asImageBitmap
import androidx.compose.ui.graphics.painter.BitmapPainter
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.text.style.TextDirection
import androidx.compose.ui.unit.dp
import androidx.core.graphics.drawable.toBitmap
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import org.maplevpn.app.Account
import org.maplevpn.app.Apps
import org.maplevpn.app.BuildConfig
import org.maplevpn.app.PathInfo
import org.maplevpn.app.Phase
import org.maplevpn.app.Status
import org.maplevpn.app.Store
import org.maplevpn.app.Subscription
import org.maplevpn.app.Updates
import org.maplevpn.app.Vpn
import org.maplevpn.app.Words
import vpn.maple.mobile.Mobile

private fun describe(tag: String, paths: List<PathInfo>, w: Words): String {
    val families = paths.map { it.family }.distinct()
    val site = paths.firstOrNull { it.tag == tag }?.site.orEmpty()
    val same = families.filter { f -> paths.any { it.family == f && it.site == site } }
    val number = same.indexOf(tag.substringBefore('~')) + 1
    return Subscription.siteName(site) + if (same.size > 1) " " + w.number(number) else ""
}

@Composable
fun PathsPage(status: Status, onBack: () -> Unit) {
    val w = LocalWords.current
    val mood = paper()
    LaunchedEffect(Unit) {
        while (true) {
            withContext(Dispatchers.Default) { Vpn.refresh(changes = true) }
            delay(1500)
        }
    }
    Page(w.paths, mood, onBack) {
        Say(w.pathsHint, Type.body, mood.soft, Modifier.padding(bottom = 12.dp))
        if (status.paths.isEmpty()) Say(w.offHint, Type.strong, mood.text)
        for ((family, members) in status.paths.groupBy { it.family }) {
            val best = members.firstOrNull { it.active } ?: members.firstOrNull { it.alive } ?: members.first()
            Row(Modifier.fillMaxWidth().heightIn(min = 58.dp), Arrangement.spacedBy(14.dp), Alignment.CenterVertically) {
                val used = members.any { it.active }
                Box(Modifier.size(10.dp).clip(CircleShape).background(if (used) mood.used else if (best.alive) mood.soft else mood.alert))
                Column(Modifier.weight(1f)) {
                    Say(describe(family, status.paths, w), Type.strong, mood.text)
                    Say(family, Type.small.copy(textDirection = TextDirection.Ltr), mood.soft)
                }
                Column(horizontalAlignment = Alignment.End) {
                    val state = when {
                        used -> w.inUse
                        !best.alive -> if (status.phase == Phase.On) w.blocked else w.untested
                        best.resting -> w.slow
                        else -> w.ping(best.ping)
                    }
                    Say(state, Type.strong, if (used) mood.text else mood.soft)
                    if (used && best.speed >= 100) Say(w.fastest(w.speed(best.speed * 1000L)), Type.small, mood.soft)
                }
            }
        }
        if (status.paths.isNotEmpty()) {
            Spacer(Modifier.height(12.dp))
            Button(w.testAgain, mood.plate, mood.text, Modifier.fillMaxWidth()) { Mobile.recheck() }
        }
        val known = status.changes.filter { it.kind == "switch" || it.kind == "down" }
        if (known.isNotEmpty()) {
            Say(w.changes, Type.figure, mood.text, Modifier.padding(top = 26.dp, bottom = 4.dp))
            for (c in known.take(12)) {
                Row(Modifier.fillMaxWidth().padding(vertical = 5.dp), Arrangement.spacedBy(14.dp)) {
                    Say(w.clock(c.time), Type.body, mood.soft)
                    Say(w.change(c, describe(c.from, status.paths, w), describe(c.to, status.paths, w)), Type.body, mood.text, Modifier.weight(1f))
                }
            }
        }
    }
}

@Composable
fun ReportPage(onBack: () -> Unit) {
    val w = LocalWords.current
    val mood = paper()
    val context = LocalContext.current
    val scope = rememberCoroutineScope()
    val foreign = Subscription.account.value?.foreign == true
    var note by rememberSaveable { mutableStateOf("") }
    var state by remember { mutableStateOf("") }
    Page(w.reportTitle, mood, onBack) {
        Field(note, w.reportNote, mood, { note = it.take(500) })
        Say(w.reportHint, Type.small, mood.soft, Modifier.padding(vertical = 12.dp))
        val text = when (state) {
            "sending" -> w.sending
            "sent" -> w.sent
            else -> w.send
        }
        Button(text, Teal, Color.White, Modifier.fillMaxWidth(), if (state == "sent") Lines.check else null, enabled = !foreign && state != "sending" && state != "sent") {
            state = "sending"
            scope.launch {
                state = withContext(Dispatchers.IO) {
                    runCatching { Mobile.report(Store.link, Phone.describe(context), note) }.fold({ "sent" }, { "failed" })
                }
                if (state == "sent") {
                    delay(1400)
                    onBack()
                }
            }
        }
        if (foreign) Say(w.foreignReport, Type.body, mood.soft, Modifier.padding(top = 14.dp))
        if (state == "failed") Say(w.notSent, Type.body, mood.alert, Modifier.padding(top = 14.dp))
    }
}

@Composable
fun SettingsPage(
    account: Account?, onBack: () -> Unit, onLanguage: (String) -> Unit, onApps: () -> Unit, onLink: () -> Unit,
    batteryAllowed: Boolean, onBattery: () -> Unit, onUpdate: () -> Unit,
) {
    val w = LocalWords.current
    val mood = paper()
    val context = LocalContext.current
    val scope = rememberCoroutineScope()
    var prefer by remember { mutableStateOf(Store.prefer) }
    var boot by remember { mutableStateOf(Store.startWithPhone) }
    var local by remember { mutableStateOf(Store.localSkip) }
    var checking by remember { mutableStateOf("") }
    val outside by produceState(-1) { value = withContext(Dispatchers.IO) { Apps.outside(context).size } }
    Page(w.settings, mood, onBack) {
        Say(w.language, Type.strong, mood.text, Modifier.padding(bottom = 8.dp))
        Choice(listOf("fa" to "فارسی", "en" to "English"), Store.language, mood, onLanguage)
        if (account != null && account.sites.size > 1) {
            Say(w.exit, Type.strong, mood.text, Modifier.padding(top = 22.dp))
            Say(w.exitHint, Type.small, mood.soft, Modifier.padding(bottom = 8.dp))
            Choice(listOf("" to w.automatic) + account.sites.keys.sortedDescending().map { it to Subscription.siteName(it) }, prefer, mood) {
                prefer = it
                Store.prefer = it
                Mobile.prefer(it.ifEmpty { account.prefer })
            }
        }
        Spacer(Modifier.height(16.dp))
        SwitchSetting(w.localSkip, w.localSkipHint, mood, local) {
            local = it
            Store.localSkip = it
            Vpn.restart(context)
        }
        Setting(w.apps, if (outside < 0) null else w.appsCount(w.number(outside)), mood, onApps) { Icon(Lines.open, null, Modifier.size(22.dp), mood.soft) }
        SwitchSetting(w.startWithPhone, w.startWithPhoneHint, mood, boot) {
            boot = it
            Store.startWithPhone = it
        }
        Setting(w.background, w.backgroundHint, mood, if (batteryAllowed) null else onBattery) {
            Say(if (batteryAllowed) w.allowed else w.allow, Type.strong, if (batteryAllowed) mood.soft else mood.text)
        }
        if (account != null) {
            val quota = account.quota.takeIf { it > 0 }?.let(w::size)
            if (account.foreign) Setting(w.subscription, (if (account.name.isEmpty()) "" else "\u2068${account.name}\u2069\n") + w.foreign, mood)
            else Setting(w.subscription, "\u2068${account.name}\u2069 · ${w.usage(w.size(account.used), quota)}\n${w.until(account.expire.takeIf { it > 0 }?.let(w::date))}", mood)
        }
        Setting(w.changeLink, null, mood, onLink) { Icon(Lines.open, null, Modifier.size(22.dp), mood.soft) }
        Setting(
            "${w.version} ${w.release(BuildConfig.VERSION_NAME)}",
            when (checking) {
                "" -> w.checkUpdate
                "busy" -> "…"
                "newest" -> w.upToDate
                else -> w.noAnswer
            },
            mood,
            {
                checking = "busy"
                scope.launch {
                    val answered = withContext(Dispatchers.IO) { Updates.check(now = true) }
                    checking = if (!answered) "failed" else "newest"
                    if (answered && Updates.offer.value != null) onUpdate()
                }
            },
        ) { if (checking == "busy") CircularProgressIndicator(Modifier.size(20.dp), mood.soft, 2.dp) }
        Setting(w.source, w.sourceHint, mood, if (BuildConfig.SOURCE_URL.isEmpty()) null else ({
            runCatching { context.startActivity(Intent(Intent.ACTION_VIEW, Uri.parse(BuildConfig.SOURCE_URL))) }
        }))
        Say(w.designed, Type.small, mood.soft, Modifier.padding(top = 14.dp))
    }
}

@Composable
fun AppsPage(onBack: () -> Unit) {
    val w = LocalWords.current
    val mood = paper()
    val context = LocalContext.current
    val list by produceState<List<Apps.Entry>?>(null) { value = withContext(Dispatchers.IO) { Apps.list(context) } }
    var changed by remember { mutableStateOf(mapOf<String, Boolean>()) }
    Page(w.apps, mood, { if (changed.isNotEmpty()) Vpn.restart(context); onBack() }, scroll = false) {
        val apps = list
        if (apps == null) {
            Box(Modifier.fillMaxWidth().padding(40.dp), Alignment.Center) { CircularProgressIndicator(color = mood.soft) }
            return@Page
        }
        LazyColumn {
            item { Say(w.appsHint, Type.body, mood.soft, Modifier.padding(bottom = 12.dp)) }
            items(apps, key = { it.name }) { app ->
                val outside = changed[app.name] ?: app.outside
                Row(
                    Modifier.fillMaxWidth().toggleable(outside, role = Role.Switch) {
                        Apps.set(app.name, it)
                        changed = changed + (app.name to it)
                    }.heightIn(min = 62.dp),
                    Arrangement.spacedBy(14.dp),
                    Alignment.CenterVertically,
                ) {
                    val picture = remember(app.name) { BitmapPainter(app.icon.toBitmap(96, 96).asImageBitmap()) }
                    androidx.compose.foundation.Image(picture, null, Modifier.size(38.dp))
                    Say(app.label, Type.strong, mood.text, Modifier.weight(1f), lines = 2)
                    Toggle(outside, mood)
                }
            }
            item { Spacer(Modifier.height(24.dp)) }
        }
    }
}
