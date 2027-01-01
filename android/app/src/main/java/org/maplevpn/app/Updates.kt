package org.maplevpn.app

import android.app.PendingIntent
import android.content.Intent
import android.content.pm.PackageInstaller
import android.net.ConnectivityManager
import android.net.NetworkCapabilities
import android.net.Uri
import android.os.Build
import android.provider.Settings
import androidx.core.content.FileProvider
import androidx.core.content.getSystemService
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.coroutineScope
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.isActive
import kotlinx.coroutines.launch
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import kotlinx.coroutines.withContext
import org.json.JSONObject
import vpn.maple.mobile.Mobile
import java.io.File

/** A new version: found, downloaded and installed from inside the app. The engine checks our signature on the list. */
object Updates {
    data class Offer(val version: String, val notes: Map<String, String>, val size: Long)

    val offer = MutableStateFlow<Offer?>(null)

    /** Percent of the running download, -1 = none, 101 = the phone is installing it. */
    val progress = MutableStateFlow(-1)
    val problem = MutableStateFlow("")

    /** The phone has not finished the installation for a while: the button comes back, and takes the other way. */
    val quiet = MutableStateFlow(false)
    private val later = CoroutineScope(SupervisorJob() + Dispatchers.Default)
    private var waiting: Job? = null

    /** A page of the phone that has to be shown before it installs. Android drops it silently while the app is not open. */
    @Volatile
    private var question: Intent? = null
    @Volatile
    private var front = false

    /** The running installation. An older one that was given up reports its end too. */
    @Volatile
    var session = -1
    const val SESSION = "session"

    /** The two ways to install: through this app, or by handing the file to the installer of the phone. */
    private var byPhone = false

    /** The offered version is already on the phone. */
    val loaded = MutableStateFlow(false)
    private var found = 0L
    private val one = Mutex()
    private val file get() = File(App.self.cacheDir, "update.apk")

    private val abi = Build.SUPPORTED_ABIS.first { it in setOf("arm64-v8a", "armeabi-v7a", "x86_64") }

    /**
     * Asks at most every half hour, unless the user wants to know now. The list is small, and a new version that is not
     * offered for hours looks as if there were none. False when the server did not answer.
     */
    fun check(now: Boolean = false, every: Long = 1800_000L): Boolean {
        if (!now && System.currentTimeMillis() - maxOf(Store.updateChecked, found) < every) return true
        val answer = try {
            Mobile.checkUpdate(abi)
        } catch (_: Exception) {
            return false
        }
        // An offer is not stored: the app has to ask again after a restart, or the offer would be gone for hours.
        found = System.currentTimeMillis()
        if (answer.isEmpty()) {
            Store.updateChecked = found
            if (progress.value < 0) file.delete() // what is left of the last update
        }
        val before = offer.value?.version
        offer.value = answer.takeIf { it.isNotEmpty() }?.let {
            val o = JSONObject(it)
            val notes = o.optJSONObject("notes")
            Offer(o.getString("version"), notes?.keys()?.asSequence()?.associateWith { key -> notes.getString(key) } ?: emptyMap(), o.optLong("size"))
        }
        if (offer.value?.version != before) loaded.value = false
        return true
    }

    /**
     * Fetches the new version in advance, so that one tap is enough, and tells the user when the app is not open. Not over
     * mobile data, which many pay for by the megabyte: there it waits for the tap.
     */
    suspend fun prepare(open: Boolean) = withContext(Dispatchers.IO) {
        val now = offer.value ?: return@withContext
        if (!loaded.value && unmetered()) one.withLock {
            loaded.value = runCatching { Mobile.downloadUpdate(abi, file.path) }.isSuccess
        }
        // again and again until it is installed: people who wait are left with paths that may be closed by then
        if (!open && (Store.toldUpdate != now.version || System.currentTimeMillis() - Store.toldUpdateAt > 2 * 3600_000L)) {
            Store.toldUpdate = now.version
            Store.toldUpdateAt = System.currentTimeMillis()
            Notice.update(App.self, now.version)
        }
    }

    @Suppress("DEPRECATION")
    private fun unmetered(): Boolean {
        val manager = App.self.getSystemService<ConnectivityManager>() ?: return false
        val real = manager.allNetworks.mapNotNull(manager::getNetworkCapabilities).filter {
            !it.hasTransport(NetworkCapabilities.TRANSPORT_VPN) && it.hasCapability(NetworkCapabilities.NET_CAPABILITY_INTERNET)
        }
        return real.isNotEmpty() && real.any { it.hasTransport(NetworkCapabilities.TRANSPORT_WIFI) && it.hasCapability(NetworkCapabilities.NET_CAPABILITY_NOT_METERED) }
    }

    /** Null when this app may install its own update, otherwise the page of the phone's settings that allows it. */
    fun permission(): Intent? =
        if (Build.VERSION.SDK_INT < 26 || App.self.packageManager.canRequestPackageInstalls()) null
        else Intent(Settings.ACTION_MANAGE_UNKNOWN_APP_SOURCES, Uri.parse("package:${App.self.packageName}"))

    suspend fun install() = withContext(Dispatchers.IO) {
        if (progress.value >= 0 && !quiet.value) return@withContext
        byPhone = if (quiet.value || problem.value in setOf("stopped", "install")) !byPhone else false
        quiet.value = false
        question = null
        session = -1
        problem.value = ""
        progress.value = 0
        try {
            coroutineScope {
                val watch = launch {
                    while (isActive) {
                        progress.value = Mobile.updateProgress().coerceIn(0, 100)
                        delay(300)
                    }
                }
                try {
                    one.withLock { Mobile.downloadUpdate(abi, file.path) }
                } finally {
                    watch.cancel()
                }
            }
        } catch (_: Exception) {
            return@withContext failed("download")
        }
        progress.value = 101
        Notice.updated(App.self)
        patience(12_000)
        Store.installed = if (byPhone) "phone" else "app"
        App.self.packageManager.packageInstaller.run { mySessions.forEach { runCatching { abandonSession(it.sessionId) } } } // of the last try
        try {
            if (byPhone) ask(handOver(file)) else commit(file)
        } catch (e: Exception) {
            Store.installed += " " + e
            failed("install")
        }
    }

    private fun patience(ms: Long) {
        waiting?.cancel()
        waiting = later.launch {
            delay(ms)
            if (progress.value > 100) quiet.value = true
        }
    }

    /**
     * Shows a page of the phone now, or as soon as the app is in front again. It is kept in both cases: Android also drops
     * it when the user leaves the app in the same moment, and says so to nobody.
     */
    fun ask(page: Intent) {
        page.addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
        Store.installed += if (front) " asked" else " later"
        question = page.takeIf { !front || !byPhone } // the installer of the phone does not tell when the user says no
        if (front) App.self.startActivity(page)
        else offer.value?.let { Notice.update(App.self, it.version) }
    }

    /** The app came to the front or left it. Android shows pages of other apps for us only while it is there. */
    fun front(now: Boolean) {
        front = now
        if (!now || progress.value <= 100) return
        val page = question
        question = null
        patience(if (page == null) 3_000 else 12_000)
        if (page != null) later.launch {
            delay(700) // the answer to the question may be on its way
            if (front && progress.value > 100 && (byPhone || App.self.packageManager.packageInstaller.getSessionInfo(session) != null)) {
                Store.installed += " again"
                runCatching { App.self.startActivity(page) }.onFailure { failed("install") }
            }
        }
    }

    private fun handOver(file: File) = Intent(Intent.ACTION_VIEW)
        .setDataAndType(FileProvider.getUriForFile(App.self, App.self.packageName + ".files", file), "application/vnd.android.package-archive")
        .addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION)

    fun failed(why: String) {
        waiting?.cancel()
        quiet.value = false
        question = null
        progress.value = -1
        problem.value = why
    }

    private fun commit(file: File) {
        val app = App.self
        val installer = app.packageManager.packageInstaller
        val params = PackageInstaller.SessionParams(PackageInstaller.SessionParams.MODE_FULL_INSTALL)
        params.setAppPackageName(app.packageName)
        params.setSize(file.length())
        if (Build.VERSION.SDK_INT >= 31) params.setRequireUserAction(PackageInstaller.SessionParams.USER_ACTION_NOT_REQUIRED)
        val id = installer.createSession(params)
        session = id
        installer.openSession(id).use { writer ->
            writer.openWrite("maple.apk", 0, file.length()).use { out ->
                file.inputStream().use { it.copyTo(out) }
                writer.fsync(out)
            }
            val mutable = if (Build.VERSION.SDK_INT >= 31) PendingIntent.FLAG_MUTABLE else 0
            val result = PendingIntent.getBroadcast(app, id, Intent(app, InstallReceiver::class.java).putExtra(SESSION, id), PendingIntent.FLAG_UPDATE_CURRENT or mutable)
            writer.commit(result.intentSender)
        }
    }
}
