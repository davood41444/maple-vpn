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
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import org.maplevpn.app.ui.AppsPage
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
import org.maplevpn.app.ui.Type
import org.maplevpn.app.ui.Welcome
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

class MainActivity : ComponentActivity() {
    /** A link that was opened or shared into the app, or the address of a shared picture of its QR code. */
    private val incoming = mutableStateOf("")

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        enableEdgeToEdge()
        if (savedInstanceState == null) accept(intent)
        setContent { Root(incoming.value) { incoming.value = "" } }
    }

    override fun onNewIntent(intent: Intent) {
        super.onNewIntent(intent)
        accept(intent)
    }

    private fun accept(intent: Intent) {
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
private fun Root(incoming: String, onTaken: () -> Unit) {
    var language by remember { mutableStateOf(Store.language) }
    var page by rememberSaveable { mutableStateOf(if (Store.link.isEmpty()) LINK else HOME) }
    var above by rememberSaveable { mutableStateOf(SETTINGS) } // the page from which the servers were opened
    var offered by rememberSaveable { mutableStateOf("") }
    var picture by remember { mutableStateOf<Uri?>(null) }
    val status by Vpn.status.collectAsState()
    val problem by Vpn.problem.collectAsState()
    val account by Subscription.account.collectAsState()
    val context = LocalContext.current
    val scope = rememberCoroutineScope()
    val w = words(language)

    var resumed by remember { mutableIntStateOf(0) }
    val lifecycle = LocalLifecycleOwner.current.lifecycle
    LaunchedEffect(Unit) {
        lifecycle.repeatOnLifecycle(Lifecycle.State.STARTED) {
            resumed++
            if (Store.wanted && Vpn.refresh().phase == Phase.Off && Vpn.ready(context)) runCatching { Vpn.start(context) } // the phone had ended it
            launch(Dispatchers.IO) {
                // usage, messages and new versions, when the app is opened
                val age = System.currentTimeMillis() / 1000 - (Subscription.account.value?.fetched ?: 0)
                if (Store.link.isNotEmpty() && age > 1800) runCatching { Subscription.fetch() }
                Updates.check()
            }
            while (true) {
                withContext(Dispatchers.Default) { Vpn.refresh() }
                delay(1000 - System.currentTimeMillis() % 1000) // on the second, so that the clock never skips one
            }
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

    val askInstall = rememberLauncherForActivityResult(StartActivityForResult()) {
        if (Updates.permission() == null) scope.launch { Updates.install() } else Updates.failed("source")
    }

    fun update() {
        page = HOME
        val permission = Updates.permission()
        if (permission != null) askInstall.launch(permission) else scope.launch { Updates.install() }
    }

    fun language(new: String) {
        Store.language = new
        language = new
        Notice.channel(context)
        Notice.show(context, status)
    }

    val home = page == HOME
    val mood = if (home) moodOf(status.phase) else paper()
    Bars(mood)
    val direction = if (w.rtl) LayoutDirection.Rtl else LayoutDirection.Ltr
    CompositionLocalProvider(LocalWords provides w, LocalLayoutDirection provides direction) {
        BackHandler(page == SCAN || !home && Store.link.isNotEmpty()) { page = when (page) { SCAN -> LINK; LINK -> SERVERS; SERVERS -> above; APPS -> SETTINGS; else -> HOME } }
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
                    status, problem, { MainStrip(it, account, resumed, ::update) }, ::toggle,
                    onPaths = { page = PATHS }, onReport = { page = REPORT }, onSettings = { page = SETTINGS }, onUpdate = ::update,
                )

                PATHS -> PathsPage(status, { above = PATHS; page = SERVERS }) { page = HOME }
                SERVERS -> ServersPage({ page = above }) { offered = ""; picture = null; page = LINK }
                REPORT -> ReportPage { page = HOME }
                APPS -> AppsPage { page = SETTINGS }
                SCAN -> ScanPage({ page = LINK }) {
                    offered = it
                    page = LINK
                }

                SETTINGS -> SettingsPage(
                    account, { page = HOME }, ::language, { page = APPS }, { above = SETTINGS; page = SERVERS },
                    remember(resumed) { Phone.runsInBackground(context) },
                    { runCatching { context.startActivity(Phone.askForBackground()) } }, ::update,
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
private fun MainStrip(mood: Mood, account: Account?, resumed: Int, onUpdate: () -> Unit) {
    val w = LocalWords.current
    val context = LocalContext.current
    val status by Vpn.status.collectAsState()
    val offer by Updates.offer.collectAsState()
    val progress by Updates.progress.collectAsState()
    val failed by Updates.problem.collectAsState()
    var closed by remember { mutableIntStateOf(0) }
    val now = System.currentTimeMillis()
    val notice = account?.notice?.let { it[Store.language] ?: it["en"] }.orEmpty()
    val asleep = remember(resumed, closed, status.phase) {
        status.phase == Phase.On && now - Store.batteryLater > 7 * 86_400_000L && !Phone.runsInBackground(context)
    }
    val left = account?.takeIf { it.quota > 0 }?.let { (it.quota - it.used).coerceAtLeast(0) }
    val update = offer
    when {
        // the hint comes with the download: later the message of Play Protect covers it
        progress in 0..100 -> Strip(w.updating(w.number(progress)) + "\n" + w.scanHint, mood, null, {})
        progress > 100 -> Strip(w.installing + "\n" + w.scanHint, mood, null, {})
        update != null -> {
            val notes = update.notes[Store.language] ?: update.notes["en"].orEmpty()
            val text = if (failed.isEmpty()) listOf(w.updateReady(w.release(update.version)), notes).filter { it.isNotEmpty() }.joinToString("\n") else w.problem(failed)
            Strip(text, mood, w.updateNow, onUpdate)
        }

        notice.isNotEmpty() && notice != Store.seenNotice && closed >= 0 ->
            Strip(notice, mood, w.gotIt, { Store.seenNotice = notice; closed++ })

        asleep -> Strip(
            w.battery, mood, w.allow, { runCatching { context.startActivity(Phone.askForBackground()) } },
            w.later, { Store.batteryLater = now; closed++ },
        )

        account != null && left != null && left < account.quota / 10 -> Strip(w.nearlyUsed(w.size(left)), mood, null, {})
        account != null && account.expire > 0 && account.expire * 1000 - now < 5 * 86_400_000L -> Strip(w.endsSoon(w.date(account.expire)), mood, null, {})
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
