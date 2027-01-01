package org.maplevpn.app

import android.Manifest
import android.content.Intent
import android.net.Uri
import android.os.Build
import android.os.Bundle
import androidx.activity.ComponentActivity
import androidx.activity.compose.BackHandler
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.compose.setContent
import androidx.activity.enableEdgeToEdge
import androidx.activity.result.contract.ActivityResultContracts.RequestPermission
import androidx.activity.result.contract.ActivityResultContracts.StartActivityForResult
import androidx.compose.animation.AnimatedContent
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.slideInHorizontally
import androidx.compose.animation.togetherWith
import androidx.compose.material3.AlertDialog
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.MutableState
import androidx.compose.runtime.SideEffect
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalLayoutDirection
import androidx.compose.ui.platform.LocalView
import androidx.compose.ui.unit.LayoutDirection
import androidx.core.content.IntentCompat
import androidx.core.view.WindowCompat
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.compose.LocalLifecycleOwner
import androidx.lifecycle.repeatOnLifecycle
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.awaitCancellation
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import org.maplevpn.app.ui.AppsPage
import org.maplevpn.app.ui.Doors
import org.maplevpn.app.ui.Home
import org.maplevpn.app.ui.Link
import org.maplevpn.app.ui.LocalWords
import org.maplevpn.app.ui.Mood
import org.maplevpn.app.ui.PathsPage
import org.maplevpn.app.ui.Phone
import org.maplevpn.app.ui.ReportPage
import org.maplevpn.app.ui.Say
import org.maplevpn.app.ui.ScanPage
import org.maplevpn.app.ui.ServersPage
import org.maplevpn.app.ui.SettingsPage
import org.maplevpn.app.ui.Strip
import org.maplevpn.app.ui.TelegramPage
import org.maplevpn.app.ui.Type
import org.maplevpn.app.ui.Welcome
import org.maplevpn.app.ui.isStuck
import org.maplevpn.app.ui.moodOf
import org.maplevpn.app.ui.paper
import vpn.maple.mobile.Mobile

private const val HOME = "home"
private const val LINK = "link"
private const val SCAN = "scan"
private const val PATHS = "paths"
private const val REPORT = "report"
private const val SETTINGS = "settings"
private const val APPS = "apps"
private const val SERVERS = "servers"
private const val TELEGRAM = "telegram"

class MainActivity : ComponentActivity() {
    /** A link that was opened or shared into the app, or the address of a shared picture of its QR code. */
    private val incoming = mutableStateOf("")

    /** The notification about a new version was tapped. */
    private val updating = mutableStateOf(false)

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        enableEdgeToEdge()
        if (savedInstanceState == null) accept(intent)
        setContent { Root(incoming.value, updating) { incoming.value = "" } }
    }

    override fun onNewIntent(intent: Intent) {
        super.onNewIntent(intent)
        accept(intent)
    }

    override fun onStart() {
        super.onStart()
        Vpn.watched = true
    }

    override fun onResume() {
        super.onResume()
        Updates.front(true)
    }

    override fun onPause() {
        Updates.front(false)
        super.onPause()
    }

    override fun onStop() {
        Vpn.watched = false
        super.onStop()
    }

    private fun accept(intent: Intent) {
        if (intent.action == Notice.UPDATE) updating.value = true
        if (intent.action == Intent.ACTION_SEND && intent.type?.startsWith("image/") == true) {
            incoming.value = IntentCompat.getParcelableExtra(intent, Intent.EXTRA_STREAM, Uri::class.java)?.takeIf { it.scheme == "content" }?.toString().orEmpty()
            return
        }
        val text = when (intent.action) {
            Intent.ACTION_VIEW -> intent.dataString
            Intent.ACTION_SEND -> intent.getStringExtra(Intent.EXTRA_TEXT)
            else -> null
        } ?: return
        incoming.value = runCatching { Mobile.parseLink(text) }.getOrDefault("").takeIf { it != Store.link }.orEmpty()
    }
}

@Composable
private fun Root(incoming: String, updating: MutableState<Boolean>, onTaken: () -> Unit) {
    var language by remember { mutableStateOf(Store.language) }
    var page by rememberSaveable { mutableStateOf(if (Store.link.isEmpty()) LINK else HOME) }
    var above by rememberSaveable { mutableStateOf(SETTINGS) } // the page from which the servers or Telegram were opened
    var offered by rememberSaveable { mutableStateOf("") }
    var picture by remember { mutableStateOf<Uri?>(null) }
    val status by Vpn.status.collectAsState()
    val problem by Vpn.problem.collectAsState()
    val account by Subscription.account.collectAsState()
    val context = LocalContext.current
    val scope = rememberCoroutineScope()
    val w = words(language)
    Type.suit(language)

    var resumed by remember { mutableIntStateOf(0) }
    val lifecycle = LocalLifecycleOwner.current.lifecycle
    LaunchedEffect(Unit) {
        lifecycle.repeatOnLifecycle(Lifecycle.State.STARTED) {
            if (Store.wanted && Vpn.refresh().phase == Phase.Off && Vpn.ready(context)) runCatching { Vpn.start(context) } // the phone had ended it
            launch(Dispatchers.Default) { if (!Mobile.running()) Mobile.prepare() }
            launch(Dispatchers.IO) {
                // usage, messages and new versions, when the app is opened
                while (true) { // the app may stay open for a long time, and the first question may come before the connection
                    val age = System.currentTimeMillis() / 1000 - (Subscription.account.value?.fetched ?: 0)
                    if (Store.link.isNotEmpty() && age > 540) runCatching { Subscription.fetch() }
                    val heard = Updates.check()
                    Updates.prepare(open = true)
                    delay(if (heard) 600_000 else 60_000)
                }
            }
            while (true) {
                withContext(Dispatchers.Default) { Vpn.refresh() }
                delay(1000 - System.currentTimeMillis() % 1000) // on the second, so that the clock never skips one
            }
        }
    }

    LaunchedEffect(Unit) {
        // Not STARTED: the phone asks some questions in a small window above the app, which never stops for them.
        lifecycle.repeatOnLifecycle(Lifecycle.State.RESUMED) {
            resumed++
            delay(1500) // some phones take a moment to note the answer
            resumed++
        }
    }

    val askNotifications = rememberLauncherForActivityResult(RequestPermission()) {}
    fun connect() {
        Vpn.start(context)
        if (Build.VERSION.SDK_INT >= 33 && !Store.askedNotifications) {
            Store.askedNotifications = true
            askNotifications.launch(Manifest.permission.POST_NOTIFICATIONS)
        }
    }

    val askVpn = rememberLauncherForActivityResult(StartActivityForResult()) {
        if (Vpn.permission(context) == null) connect() else Vpn.stopped("permission")
    }

    fun toggle() {
        if (status.phase != Phase.Off) {
            Vpn.stop(context)
            return
        }
        val permission = Vpn.permission(context)
        if (permission != null) askVpn.launch(permission) else connect()
    }

    /** Switches the emergency mode on or off, and connects. */
    fun text(on: Boolean) {
        Store.text = on
        page = HOME
        if (Vpn.status.value.phase == Phase.Off) { if (on) toggle() } else Vpn.restart(context)
    }

    val askInstall = rememberLauncherForActivityResult(StartActivityForResult()) {
        if (Updates.permission() == null) scope.launch { Updates.install() } else Updates.failed("source")
    }

    fun update() {
        page = HOME
        val permission = Updates.permission()
        if (permission != null) askInstall.launch(permission) else scope.launch { Updates.install() }
    }

    LaunchedEffect(updating.value) {
        if (!updating.value) return@LaunchedEffect
        scope.launch { // this effect ends with the next line
            withContext(Dispatchers.IO) { if (Updates.offer.value == null) Updates.check(now = true) }
            if (Updates.offer.value != null) update()
        }
        updating.value = false
    }

    var asking by remember { mutableStateOf(false) } // whether to change to the emergency mode

    // a new version: the question comes back every time the app is opened, until it is installed
    val offer by Updates.offer.collectAsState()
    val installing by Updates.progress.collectAsState()
    var remind by remember { mutableStateOf(true) }
    LaunchedEffect(Unit) {
        lifecycle.repeatOnLifecycle(Lifecycle.State.STARTED) {
            try {
                awaitCancellation()
            } finally {
                if (Updates.progress.value < 0) remind = true
            }
        }
    }

    fun language(new: String) {
        Store.language = new
        language = new
        Notice.channel(context)
        Notice.show(context, status)
    }

    val home = page == HOME
    val mood = if (home) moodOf(status.face) else paper()
    Bars(mood)
    val direction = if (w.rtl) LayoutDirection.Rtl else LayoutDirection.Ltr
    CompositionLocalProvider(LocalWords provides w, LocalLayoutDirection provides direction) {
        BackHandler(page == SCAN || !home && Store.link.isNotEmpty()) { page = when (page) { SCAN -> LINK; LINK -> SERVERS; SERVERS, TELEGRAM -> above; APPS -> SETTINGS; else -> HOME } }
        AnimatedContent(
            page,
            transitionSpec = {
                val deeper = targetState != HOME
                val side = if (w.rtl) -1 else 1
                (fadeIn() + slideInHorizontally { it / 9 * side * if (deeper) 1 else -1 }) togetherWith fadeOut()
            },
            label = "page",
        ) { shown ->
            when (shown) {
                HOME -> Home(
                    status, problem, { MainStrip(it, account, resumed, ::update, ::text) { above = HOME; page = TELEGRAM } }, ::toggle,
                    Doors(
                        paths = { page = PATHS },
                        text = if (status.text || account?.text == true) ({ if (status.text) text(false) else asking = true }) else null,
                        telegram = if (account?.telegram.isNullOrEmpty()) null else ({ above = HOME; page = TELEGRAM }),
                        report = { page = REPORT },
                    ),
                    onSettings = { page = SETTINGS }, onUpdate = ::update,
                )

                PATHS -> PathsPage(status, { above = PATHS; page = SERVERS }) { page = HOME }
                SERVERS -> ServersPage({ page = above }) { offered = ""; picture = null; page = LINK }
                TELEGRAM -> TelegramPage(account?.telegram.orEmpty()) { page = above }
                REPORT -> ReportPage { page = HOME }
                APPS -> AppsPage { page = SETTINGS }
                SCAN -> ScanPage({ page = LINK }) {
                    offered = it
                    page = LINK
                }

                SETTINGS -> SettingsPage(
                    account, { page = HOME }, ::language, { page = APPS }, { above = SETTINGS; page = SERVERS }, { above = SETTINGS; page = TELEGRAM },
                    status.text, ::text,
                    remember(resumed) { Phone.runsInBackground(context) },
                    { Phone.askForBackground(context) }, ::update,
                )

                else -> Welcome(offered, picture, ::language, { offered = ""; picture = null; page = SCAN }, if (Store.link.isEmpty()) null else ({ page = SERVERS })) {
                    offered = ""
                    picture = null
                    Vpn.problem.value = ""
                    Vpn.restart(context)
                    page = HOME
                }
            }
        }
        val new = offer
        if (new != null && remind && installing < 0 && home && !asking && !status.text && !isStuck(status)) {
            val paper = paper()
            AlertDialog(
                onDismissRequest = { remind = false },
                containerColor = paper.ground,
                title = { Say(w.updateReady(w.release(new.version)), Type.figure, paper.text) },
                text = { Say(w.updateImportant, Type.body, paper.soft) },
                confirmButton = { Link(w.updateNow, paper.used) { remind = false; update() } },
                dismissButton = { Link(w.later, paper.soft) { remind = false } },
            )
        }
        if (asking) {
            val paper = paper()
            AlertDialog(
                onDismissRequest = { asking = false },
                containerColor = paper.ground,
                title = { Say(w.textMode, Type.figure, paper.text) },
                text = { Say(w.textModeHint + "\n\n" + w.textOn, Type.body, paper.soft) },
                confirmButton = { Link(w.connect, paper.used) { asking = false; text(true) } },
                dismissButton = { Link(w.cancel, paper.soft) { asking = false } },
            )
        }
        if (incoming.startsWith("content:")) {
            SideEffect {
                offered = ""
                picture = Uri.parse(incoming)
                page = LINK
                onTaken()
            }
        } else if (incoming.isNotEmpty()) {
            if (Store.link.isEmpty()) {
                SideEffect {
                    offered = incoming
                    page = LINK
                    onTaken()
                }
            } else {
                val paper = paper()
                AlertDialog(
                    onDismissRequest = onTaken,
                    containerColor = paper.ground,
                    title = { Say(w.replaceTitle, Type.figure, paper.text) },
                    text = { Say(w.replaceText(if (incoming.startsWith("https://")) incoming.substring(8).substringBefore('/') else w.foreignServer + " (${incoming.substringBefore(':')})"), Type.body, paper.soft) },
                    confirmButton = {
                        Link(w.replace, paper.text) {
                            offered = incoming
                            page = LINK
                            onTaken()
                        }
                    },
                    dismissButton = { Link(w.cancel, paper.soft, onTaken) },
                )
            }
        }
    }
}

/** The one thing the user should know now, the most important first. */
@Composable
private fun MainStrip(mood: Mood, account: Account?, resumed: Int, onUpdate: () -> Unit, onText: (Boolean) -> Unit, onTelegram: () -> Unit) {
    val w = LocalWords.current
    val context = LocalContext.current
    val status by Vpn.status.collectAsState()
    val offer by Updates.offer.collectAsState()
    val progress by Updates.progress.collectAsState()
    val failed by Updates.problem.collectAsState()
    val loaded by Updates.loaded.collectAsState()
    val quiet by Updates.quiet.collectAsState()
    var closed by remember { mutableIntStateOf(0) }
    val now = System.currentTimeMillis()
    val notice = account?.notice?.let { it[Store.language] ?: it["en"] }.orEmpty()
    val asleep = remember(resumed, closed, status.phase) {
        status.phase == Phase.On && now - Store.batteryLater > 7 * 86_400_000L && !Phone.runsInBackground(context)
    }
    val left = account?.takeIf { it.quota > 0 }?.let { (it.quota - it.used).coerceAtLeast(0) }
    val update = offer
    val telegram = account?.telegram.orEmpty()
    val stuck = isStuck(status)
    when {
        // the hint comes with the download: later the message of Play Protect covers it
        progress in 0..100 -> Strip(w.updating(w.number(progress)) + "\n" + w.scanHint, mood, null, {})
        progress > 100 -> Strip(w.installing + "\n" + w.scanHint, mood, w.updateNow.takeIf { quiet }, onUpdate)
        status.text -> Strip(w.textOn, mood, w.normalMode, { onText(false) }, w.telegram.takeIf { stuck && telegram.isNotEmpty() }, onTelegram)
        stuck && account?.text == true -> Strip(w.textNow, mood, w.textMode, { onText(true) }, w.telegram.takeIf { telegram.isNotEmpty() }, onTelegram)
        stuck && telegram.isNotEmpty() -> Strip(w.telegramNow, mood, w.telegram, onTelegram) // an update would not arrive either
        update != null -> {
            val text = if (failed.isEmpty()) listOf(w.updateReady(w.release(update.version)), w.updateImportant, if (loaded) w.updateLoaded else "").filter { it.isNotEmpty() }.joinToString("\n") else w.problem(failed)
            Strip(text, mood, w.updateNow, onUpdate)
        }

        notice.isNotEmpty() && notice != Store.seenNotice && closed >= 0 ->
            Strip(notice, mood, w.gotIt, { Store.seenNotice = notice; closed++ })

        asleep -> Strip(
            w.battery, mood, w.allow, { Phone.askForBackground(context); Store.batteryLater = now; closed++ }, // whatever the answer is, the question was heard
            w.later, { Store.batteryLater = now; closed++ },
        )

        account != null && left != null && left < account.quota / 10 -> Strip(w.nearlyUsed(w.size(left)), mood, null, {})
        account != null && account.expire > 0 && account.expire * 1000 - now < 5 * 86_400_000L -> Strip(w.endsSoon(w.date(account.expire)), mood, null, {})
        telegram.isNotEmpty() && telegram != Store.seenTelegram && closed >= 0 ->
            Strip(w.telegramReady, mood, w.setUp, onTelegram, w.later, { Store.seenTelegram = telegram; closed++ })
    }
}

/** Dark or light icons in the status bar, to suit the colour of the screen. */
@Composable
private fun Bars(mood: Mood) {
    val view = LocalView.current
    SideEffect {
        val window = (view.context as? ComponentActivity)?.window ?: return@SideEffect
        val bars = WindowCompat.getInsetsController(window, view)
        bars.isAppearanceLightStatusBars = mood.darkIcons
        bars.isAppearanceLightNavigationBars = mood.darkIcons
        if (Build.VERSION.SDK_INT >= 29) window.isNavigationBarContrastEnforced = false
    }
}
