package org.maplevpn.app.ui

import android.content.Intent
import android.net.Uri
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.RowScope
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.selection.selectable
import androidx.compose.foundation.selection.selectableGroup
import androidx.compose.foundation.selection.toggleable
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.Icon
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.collectAsState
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
import org.maplevpn.app.LANGUAGES
import org.maplevpn.app.Phase
import org.maplevpn.app.Server
import org.maplevpn.app.Servers
import org.maplevpn.app.Status
import org.maplevpn.app.Store
import org.maplevpn.app.Subscription
import org.maplevpn.app.Trial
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

/** A line of a list from which one is chosen. */
@Composable
private fun Pick(chosen: Boolean, mood: Mood, onChoose: () -> Unit, end: @Composable () -> Unit = {}, text: @Composable () -> Unit) = Row(
    Modifier.fillMaxWidth().clip(RoundedCornerShape(12.dp)).selectable(chosen, role = Role.RadioButton, onClick = onChoose).heightIn(min = 60.dp).padding(vertical = 6.dp),
    Arrangement.spacedBy(14.dp),
    Alignment.CenterVertically,
) {
    Box(Modifier.size(22.dp).border(2.dp, if (chosen) mood.used else mood.soft, CircleShape), Alignment.Center) {
        if (chosen) Box(Modifier.size(12.dp).clip(CircleShape).background(mood.used))
    }
    Column(Modifier.weight(1f)) { text() }
    end()
}

@Composable
fun PathsPage(status: Status, onServers: () -> Unit, onBack: () -> Unit) {
    val w = LocalWords.current
    val mood = paper()
    var pin by remember(Store.pin) { mutableStateOf(Store.pin.removePrefix("path:")) } // a disconnect in the notification clears it
    val servers by Servers.list.collectAsState()
    LaunchedEffect(Unit) {
        while (true) {
            withContext(Dispatchers.Default) { Vpn.refresh(changes = true) }
            delay(1500)
        }
    }
    val account by Subscription.account.collectAsState()
    val trials by Trial.results.collectAsState()
    val testing by Trial.running.collectAsState()
    LaunchedEffect(Unit) { Trial.tidy() }
    val trial = trials[Store.link].takeIf { status.phase == Phase.Off }
    val paths = status.paths.ifEmpty { trial?.paths.orEmpty() }.ifEmpty { account?.paths.orEmpty() } // before the first test only the names are known
    val families = paths.groupBy { it.family }
    val chosen = if (families.isEmpty() || pin in families) pin else ""
    fun choose(family: String) {
        pin = family
        Vpn.choosePath(family)
    }
    // the chosen path is not the one in use: it is being tried, or it does not answer
    var away by remember { mutableStateOf(false) }
    val using = families[chosen]?.any { it.active } ?: true
    LaunchedEffect(chosen, using) {
        away = false
        if (!using) {
            delay(7000)
            away = true
        }
    }
    Page(w.paths, mood, onBack) {
        val current = servers.firstOrNull { it.link == Store.link }
        if (current != null) Card(mood) { Setting(w.server, serverName(current, servers, w), mood, onServers) { Icon(Lines.open, null, Modifier.size(22.dp), mood.soft) } }
        if (status.text) { // there is only this one way
            Say(w.textOn, Type.body, mood.text, Modifier.padding(top = 6.dp))
            return@Page
        }
        Say(w.pathsHint, Type.body, mood.soft, Modifier.padding(top = 6.dp, bottom = 12.dp))
        if (status.phase == Phase.Off && Store.link.isNotEmpty()) { // above the list, which is longer than the screen
            if (trial?.problem.orEmpty().isNotEmpty()) Say(w.problem(trial!!.problem), Type.body, mood.alert, Modifier.padding(vertical = 8.dp))
            TestButton(if (trial == null) w.testPaths else w.testAgain, testing, mood) { Trial.start(listOf(Store.link), speed = true) }
            if (account?.foreign != true) Say(w.testCost, Type.small, mood.soft, Modifier.padding(top = 6.dp))
            Spacer(Modifier.height(12.dp))
        }
        if (families.isEmpty()) Say(w.pathsOff, Type.strong, mood.text)
        else Card(mood, Modifier.selectableGroup()) {
            Pick(chosen.isEmpty(), mood, { choose("") }) {
                Say(w.automatic, Type.strong, mood.text)
                Say(w.automaticPath, Type.small, mood.soft)
            }
            for ((family, members) in families) {
                val best = members.firstOrNull { it.active } ?: members.filter { it.alive }.maxByOrNull { if (trial == null) 0 else it.speed } ?: members.first()
                val used = members.any { it.active }
                val quiet = if (members.all { it.closed }) w.blocked else w.silent
                Pick(chosen == family, mood, { choose(family) }, {
                    Column(horizontalAlignment = Alignment.End) {
                        val state = when {
                            trial != null && (trial.paths.isEmpty() || members.none { it.alive } && members.any { !it.tested }) -> if (trial.running) w.trying else ""
                            trial != null -> if (!best.alive) quiet else if (best.resting) w.slow else w.ping(best.ping)
                            status.phase == Phase.Off -> ""
                            used -> w.inUse
                            members.any { it.helps } -> w.helping
                            chosen == family && !away -> w.trying
                            !best.alive -> if (status.phase == Phase.On && members.any { it.tested }) quiet else w.untested
                            best.resting -> w.slow
                            else -> w.ping(best.ping)
                        }
                        if (state.isNotEmpty()) Say(state, Type.strong, if (used) mood.used else if (state != w.blocked) mood.soft else mood.alert)
                        if (used && best.speed >= 100 || trial != null && best.alive && best.speed > 0) Say(w.fastest(w.speed(best.speed * 1000L)), Type.small, mood.soft)
                    }
                }) {
                    Say(describe(family, paths, w), Type.strong, mood.text)
                    Say(family, Type.small.copy(textDirection = TextDirection.Ltr), mood.soft)
                }
            }
            if (away && status.phase == Phase.On) Say(w.chosenAway, Type.body, mood.alert, Modifier.padding(top = 8.dp))
        }
        if (status.phase != Phase.Off && families.isNotEmpty()) {
            Button(w.testAgain, mood.plate, mood.text, Modifier.fillMaxWidth()) { Mobile.recheck() }
        }
        val known = status.changes.filter { it.kind == "switch" || it.kind == "down" }
        if (known.isNotEmpty()) {
            Say(w.changes, Type.figure, mood.text, Modifier.padding(top = 26.dp, bottom = 4.dp))
            for (c in known.take(12)) {
                Row(Modifier.fillMaxWidth().padding(vertical = 5.dp), Arrangement.spacedBy(14.dp)) {
                    Say(w.clock(c.time), Type.body, mood.soft)
                    Say(w.change(c, describe(c.from, paths, w), describe(c.to, paths, w)), Type.body, mood.text, Modifier.weight(1f))
                }
            }
        }
    }
}

/** The name from its owner; those without one, or with the same one, get a number. */
private fun serverName(server: Server, all: List<Server>, w: Words): String {
    fun plain(s: Server) = if (s.foreign) s.name.ifEmpty { w.foreignServer } else "Maple" + if (s.name.isEmpty()) "" else " · ${s.name}"
    val same = all.filter { plain(it) == plain(server) }
    return "\u2068${plain(server)}\u2069" + if (same.size > 1) " " + w.number(same.indexOf(server) + 1) else ""
}

@Composable
private fun TestButton(text: String, testing: Boolean, mood: Mood, onStart: () -> Unit) =
    Button(if (testing) LocalWords.current.cancel else text, mood.plate, mood.text, Modifier.fillMaxWidth()) { if (testing) Trial.stop() else onStart() }

@Composable
fun ServersPage(onBack: () -> Unit, onAdd: () -> Unit) {
    val w = LocalWords.current
    val mood = paper()
    val context = LocalContext.current
    val scope = rememberCoroutineScope()
    val servers by Servers.list.collectAsState()
    var used by remember { mutableStateOf(Store.link) }
    var problem by remember { mutableStateOf("") }
    var busy by remember { mutableStateOf("") }
    var leaving by remember { mutableStateOf<Server?>(null) }
    val status by Vpn.status.collectAsState()
    val trials by Trial.results.collectAsState()
    val testing by Trial.running.collectAsState()
    LaunchedEffect(Unit) { Trial.tidy() }

    fun use(server: Server) {
        if (busy.isNotEmpty() || server.link == Store.link) return
        busy = server.link
        problem = ""
        scope.launch {
            val failed = withContext(Dispatchers.IO) { runCatching { Servers.use(server.link, cached = true) }.exceptionOrNull()?.message }
            busy = ""
            used = Store.link
            if (failed != null) problem = failed else {
                Vpn.restart(context)
                withContext(Dispatchers.IO) { runCatching { Subscription.fetch() } }
            }
        }
    }
    Page(w.servers, mood, onBack) {
        Say(w.serversHint, Type.body, mood.soft, Modifier.padding(bottom = 10.dp))
        Card(mood, Modifier.selectableGroup()) {
            for (server in servers) {
                Pick(server.link == busy.ifEmpty { used }, mood, { use(server) }, {
                    val trial = trials[server.link].takeIf { status.phase == Phase.Off }
                    val best = trial?.best
                    if (trial != null) Say(
                        if (best != null) w.ping(best.ping) else if (trial.running) w.trying else w.silent,
                        Type.strong, if (best != null || trial.running) mood.soft else mood.alert,
                    )
                    if (server.link == busy) CircularProgressIndicator(Modifier.size(20.dp), mood.soft, 2.dp)
                    else if (Servers.removable(server)) IconButton(Lines.remove, w.remove, mood.soft) { leaving = server }
                }) {
                    Say(serverName(server, servers, w), Type.strong, mood.text, lines = 2)
                    Say(if (server.foreign) w.foreignServer else w.ownServer, Type.small, mood.soft)
                }
            }
        }
        if (problem.isNotEmpty()) Say(w.problem(problem), Type.body, mood.alert, Modifier.padding(top = 10.dp))
        if (servers.any { it.foreign }) Say(w.foreignWarning, Type.small, mood.soft, Modifier.padding(top = 12.dp))
        Spacer(Modifier.height(4.dp))
        if (status.phase == Phase.Off) TestButton(w.testServers, testing, mood) { Trial.start(servers.map { it.link }, speed = false) }
        else Say(w.testOff, Type.small, mood.soft, Modifier.padding(vertical = 8.dp))
        Spacer(Modifier.height(8.dp))
        Button(w.addServer, mood.plate, mood.text, Modifier.fillMaxWidth(), Lines.add, onClick = onAdd)
    }
    leaving?.let { server ->
        AlertDialog(
            onDismissRequest = { leaving = null },
            containerColor = mood.ground,
            title = { Say(w.removeTitle(serverName(server, servers, w)), Type.figure, mood.text) },
            text = { Say(w.removeText, Type.body, mood.soft) },
            confirmButton = { Link(w.remove, mood.alert) { Servers.remove(server); leaving = null } },
            dismissButton = { Link(w.cancel, mood.soft) { leaving = null } },
        )
    }
}

/** Hands Telegram a proxy of its own. [link] comes from the panel, not everybody has one. */
@Composable
fun TelegramPage(link: String, onBack: () -> Unit) {
    val w = LocalWords.current
    val mood = paper()
    val context = LocalContext.current
    var missing by remember { mutableStateOf(false) }
    LaunchedEffect(link) { Store.seenTelegram = link }
    Page(w.telegram, mood, onBack) {
        Say(w.telegramText, Type.body, mood.text, Modifier.padding(bottom = 16.dp))
        Card(mood) {
            for ((i, step) in listOf(w.telegramStep1, w.telegramStep2, w.telegramStep3).withIndex()) {
                Row(Modifier.fillMaxWidth().padding(vertical = 6.dp), Arrangement.spacedBy(14.dp)) {
                    Say(w.number(i + 1), Type.strong, mood.used)
                    Say(step, Type.body, mood.text, Modifier.weight(1f))
                }
            }
        }
        Spacer(Modifier.height(4.dp))
        Button(w.openTelegram, Teal, Color.White, Modifier.fillMaxWidth(), enabled = link.isNotEmpty()) {
            missing = runCatching { context.startActivity(Intent(Intent.ACTION_VIEW, Uri.parse(link)).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)) }.isFailure
        }
        if (missing) Say(w.telegramMissing, Type.body, mood.alert, Modifier.padding(top = 12.dp))
        Say(w.telegramOld, Type.body, mood.soft, Modifier.padding(top = 14.dp))
        Say(w.telegramOnly, Type.small, mood.soft, Modifier.padding(top = 12.dp))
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
                    runCatching { Mobile.report(Store.link, Phone.describe(context), if (Store.installed.isEmpty()) note else note + "\n[update: " + Store.installed + "]") }.fold({ "sent" }, { "failed" })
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
    account: Account?, onBack: () -> Unit, onLanguage: (String) -> Unit, onApps: () -> Unit, onServers: () -> Unit, onTelegram: () -> Unit, text: Boolean, onText: (Boolean) -> Unit,
    batteryAllowed: Boolean, onBattery: () -> Unit, onUpdate: () -> Unit,
) {
    val w = LocalWords.current
    val mood = paper()
    val context = LocalContext.current
    val scope = rememberCoroutineScope()
    var prefer by remember(Store.pin) { mutableStateOf(if (Store.pin.isEmpty()) Store.prefer else Store.pin) } // with a path chosen by hand no country is marked
    val servers by Servers.list.collectAsState()
    var boot by remember { mutableStateOf(Store.startWithPhone) }
    var local by remember { mutableStateOf(Store.localSkip) }
    var checking by remember { mutableStateOf("") }
    val outside by produceState(-1) { value = withContext(Dispatchers.IO) { Apps.outside(context).size } }
    val further: @Composable RowScope.() -> Unit = { Icon(Lines.open, null, Modifier.size(22.dp), mood.soft) }
    Page(w.settings, mood, onBack) {
        Card(mood) {
            Say(w.language, Type.strong, mood.text, Modifier.padding(top = 6.dp, bottom = 8.dp))
            Choice(LANGUAGES, Store.language, mood, Modifier.padding(bottom = 10.dp), onLanguage)
        }
        if (account != null && account.sites.size > 1) Card(mood) {
            Say(w.exit, Type.strong, mood.text, Modifier.padding(top = 6.dp))
            Say(if (prefer.startsWith("path:")) w.exitPinned else w.exitHint, Type.small, mood.soft, Modifier.padding(bottom = 8.dp))
            Choice(listOf("" to w.automatic) + account.sites.keys.sortedDescending().map { it to Subscription.siteName(it) }, prefer, mood, Modifier.padding(bottom = 10.dp)) {
                prefer = it
                Store.prefer = it
                Vpn.choosePath("")
            }
        }
        if (text || account?.text == true || !account?.telegram.isNullOrEmpty()) Card(mood) {
            if (text || account?.text == true) SwitchSetting(w.textMode, w.textModeHint, mood, text, onText)
            if (!account?.telegram.isNullOrEmpty()) Setting(w.telegram, w.telegramHint, mood, onTelegram, further)
        }
        Card(mood) {
            SwitchSetting(w.localSkip, w.localSkipHint, mood, local) {
                local = it
                Store.localSkip = it
                Vpn.restart(context)
            }
            Setting(w.apps, if (outside < 0) null else w.appsCount(outside), mood, onApps, further)
            SwitchSetting(w.startWithPhone, w.startWithPhoneHint, mood, boot) {
                boot = it
                Store.startWithPhone = it
            }
            Setting(w.background, w.backgroundHint, mood, if (batteryAllowed) null else onBattery) {
                Say(if (batteryAllowed) w.allowed else w.allow, Type.strong, if (batteryAllowed) mood.soft else mood.used)
            }
        }
        Card(mood) {
            if (account != null) {
                val quota = account.quota.takeIf { it > 0 }?.let(w::size)
                if (account.foreign) Setting(w.subscription, (if (account.name.isEmpty()) "" else "\u2068${account.name}\u2069\n") + w.foreign, mood)
                else Setting(w.subscription, "\u2068${account.name}\u2069 · ${w.usage(w.size(account.used), quota)}\n${w.until(account.expire.takeIf { it > 0 }?.let(w::date))}", mood)
            }
            Setting(w.servers, w.serversCount(servers.size), mood, onServers, further)
        }
        Card(mood) {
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
        }
        Say(w.designed, Type.small, mood.soft, Modifier.padding(top = 4.dp, start = 18.dp))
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
