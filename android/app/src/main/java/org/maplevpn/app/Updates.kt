package org.maplevpn.app

import android.app.PendingIntent
import android.content.Intent
import android.content.pm.PackageInstaller
import android.net.ConnectivityManager
import android.net.NetworkCapabilities
import android.net.Uri
import android.os.Build
import android.provider.Settings
import androidx.core.content.getSystemService
import kotlinx.coroutines.Dispatchers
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

    /** The offered version is already on the phone. */
    val loaded = MutableStateFlow(false)
    private var found = 0L
    private val one = Mutex()
    private val file get() = File(App.self.cacheDir, "update.apk")

    private val abi = Build.SUPPORTED_ABIS.first { it in setOf("arm64-v8a", "armeabi-v7a", "x86_64") }

    /** Asks at most every six hours, unless the user wants to know now. False when the server did not answer. */
    fun check(now: Boolean = false): Boolean {
        if (!now && System.currentTimeMillis() - maxOf(Store.updateChecked, found) < 6 * 3600_000L) return true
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
        if (!open && Store.toldUpdate != now.version) {
            Store.toldUpdate = now.version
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
        if (progress.value >= 0) return@withContext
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
            progress.value = 101
            Notice.updated(App.self)
            commit(file)
        } catch (_: Exception) {
            failed("download")
        }
    }

    fun failed(why: String) {
        progress.value = -1
        problem.value = why
    }

    private fun commit(file: File) {
        val app = App.self
        val installer = app.packageManager.packageInstaller
        installer.mySessions.forEach { runCatching { installer.abandonSession(it.sessionId) } }
        val params = PackageInstaller.SessionParams(PackageInstaller.SessionParams.MODE_FULL_INSTALL)
        params.setAppPackageName(app.packageName)
        params.setSize(file.length())
        if (Build.VERSION.SDK_INT >= 31) params.setRequireUserAction(PackageInstaller.SessionParams.USER_ACTION_NOT_REQUIRED)
        val id = installer.createSession(params)
        installer.openSession(id).use { session ->
            session.openWrite("maple.apk", 0, file.length()).use { out ->
                file.inputStream().use { it.copyTo(out) }
                session.fsync(out)
            }
            val mutable = if (Build.VERSION.SDK_INT >= 31) PendingIntent.FLAG_MUTABLE else 0
            val result = PendingIntent.getBroadcast(app, id, Intent(app, InstallReceiver::class.java), PendingIntent.FLAG_UPDATE_CURRENT or mutable)
            session.commit(result.intentSender)
        }
    }
}
