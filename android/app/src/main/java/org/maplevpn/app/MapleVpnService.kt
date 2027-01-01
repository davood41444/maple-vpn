package org.maplevpn.app

import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import android.content.IntentFilter
import android.content.pm.PackageManager
import android.content.pm.ServiceInfo
import android.net.ConnectivityManager
import android.net.VpnService
import android.os.Build
import android.os.ParcelFileDescriptor
import android.os.PowerManager
import android.util.Log
import androidx.core.app.ServiceCompat
import androidx.core.content.ContextCompat
import androidx.core.content.getSystemService
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Deferred
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.async
import kotlinx.coroutines.cancel
import kotlinx.coroutines.delay
import kotlinx.coroutines.isActive
import kotlinx.coroutines.launch
import kotlinx.coroutines.runBlocking
import vpn.maple.mobile.Mobile
import vpn.maple.mobile.NetworkWatcher
import vpn.maple.mobile.Platform
import java.net.InetAddress
import java.util.concurrent.Executors

/** Keeps the engine running. Everything that starts or stops it happens on [work], one thing at a time. */
class MapleVpnService : VpnService(), Platform {
    private val work = Executors.newSingleThreadExecutor()
    private val scope = CoroutineScope(SupervisorJob() + Dispatchers.IO)
    private lateinit var networks: Networks
    private lateinit var power: PowerManager
    private var tunnel: ParcelFileDescriptor? = null

    /** The apps that stay outside the VPN. Asking for them takes a moment. */
    @Volatile
    private var outside: Deferred<List<String>>? = null

    /** A sleeping phone must not run speed tests. */
    private val idle = object : BroadcastReceiver() {
        override fun onReceive(context: Context, intent: Intent) {
            val sleeping = power.isDeviceIdleMode
            work.execute { if (sleeping) Mobile.sleep() else Mobile.wake() }
        }
    }

    override fun onCreate() {
        super.onCreate()
        networks = Networks(getSystemService<ConnectivityManager>()!!)
        power = getSystemService<PowerManager>()!!
        ContextCompat.registerReceiver(this, idle, IntentFilter(PowerManager.ACTION_DEVICE_IDLE_MODE_CHANGED), ContextCompat.RECEIVER_NOT_EXPORTED)
        scope.launch { care() }
    }

    override fun onStartCommand(intent: Intent?, flags: Int, startId: Int): Int {
        when (intent?.action) {
            STOP -> {
                Vpn.release()
                work.execute { shutDown() }
                return START_NOT_STICKY
            }

            RESTART -> {
                work.execute { if (Mobile.running()) begin(again = true) }
                return START_STICKY
            }
        }
        // START, the system's always-on switch, or the system bringing us back after it was short of memory
        foreground()
        work.execute { begin(again = false) }
        return START_STICKY
    }

    private fun foreground() {
        val type = if (Build.VERSION.SDK_INT >= 34) ServiceInfo.FOREGROUND_SERVICE_TYPE_SYSTEM_EXEMPTED else 0
        ServiceCompat.startForeground(this, Notice.ID, Notice.build(this, Vpn.status.value), type)
    }

    private fun begin(again: Boolean) {
        if (Mobile.running() && !again) return
        try {
            check(prepare(this) == null) { "permission" }
            check(Store.link.isNotEmpty()) { "link" }
            outside = scope.async(Dispatchers.IO) { Apps.outside(this@MapleVpnService) } // meanwhile the engine gets ready
            if (Subscription.account.value?.text != true) Store.text = false // another link, or the panel has taken it away
            Vpn.starting()
            show()
            if (Mobile.profile().isEmpty()) Subscription.fetch()
            Mobile.stop()
            Subscription.renewed = false
            Mobile.start(this, Store.link, Vpn.choice, Store.localSkip, Store.text)
            Store.wanted = true
            Guard.set(this)
            changed()
        } catch (e: Exception) {
            Log.w("maple", "start failed: ${e.message}")
            val reason = e.message.orEmpty().takeIf { it in CODES } ?: "engine"
            if (reason in FINAL) Store.wanted = false
            shutDown(reason)
        }
    }

    private fun shutDown(reason: String = "") {
        Mobile.stop()
        networks.stop()
        tunnel?.close()
        tunnel = null
        Vpn.stopped(reason)
        SwitchTile.update(this)
        ServiceCompat.stopForeground(this, ServiceCompat.STOP_FOREGROUND_REMOVE)
        stopSelf()
    }

    /** The user chose another VPN app, or took the permission away. */
    override fun onRevoke() {
        Store.wanted = false
        work.execute { shutDown() }
    }

    override fun onDestroy() {
        scope.cancel()
        unregisterReceiver(idle)
        work.execute {
            Mobile.stop()
            tunnel?.close()
            tunnel = null
            networks.close()
            Vpn.stopped(Vpn.problem.value)
        }
        work.shutdown()
        super.onDestroy()
    }

    /**
     * Keeps the profile fresh. While no path works the servers may have moved: ask the panel around the VPN, and start
     * again with what it says.
     */
    private suspend fun care() {
        var asked = 0L
        var looked = 0L
        while (scope.isActive) {
            // with a dark screen nobody looks, and every look costs battery
            val pause = if (power.isInteractive) 8_000L else if (Vpn.status.value.phase == Phase.On) 60_000L else 20_000L
            delay(pause)
            if (!Mobile.running() || Store.text) continue // on such a day nobody would answer
            Guard.set(this, if (pause > 8_000) 150_000 else 20_000)
            val now = System.currentTimeMillis()
            val status = Vpn.refresh()
            if (Subscription.renewed) {
                work.execute { if (Subscription.renewed) begin(again = true) }
                continue
            }
            try {
                if (status.phase != Phase.On && !status.offline && now - asked > 60_000) {
                    asked = now
                    if (Subscription.fetch(direct = true)) work.execute { if (Vpn.refresh().phase != Phase.On) begin(again = true) }
                } else if (status.phase == Phase.On && now / 1000 - (Subscription.account.value?.fetched ?: 0) > 6 * 3600 && now - asked > 600_000) {
                    asked = now
                    Subscription.fetch()
                }
                if (status.phase == Phase.On && !Vpn.watched && now - looked > 1800_000L) {
                    looked = now
                    Updates.check(every = 3 * 3600_000L)
                    Updates.prepare(open = Vpn.watched)
                }
            } catch (e: Exception) {
                if (e.message in Vpn.refused) Vpn.problem.value = e.message!!
            }
        }
    }

    private fun show() {
        Notice.show(this, Vpn.status.value)
        SwitchTile.update(this)
    }

    // What the engine asks of the phone. These calls arrive on the engine's own threads.

    override fun changed() {
        Vpn.refresh()
        show()
    }

    override fun openTun(mtu: Int, addresses: String, routes: String, dns: String): Int {
        val builder = Builder().setSession(getString(R.string.app_name)).setMtu(mtu).setConfigureIntent(Notice.open(this))
        fun each(list: String, use: (InetAddress, Int) -> Unit) = list.split(' ').filter { it.isNotEmpty() }.forEach {
            use(InetAddress.getByName(it.substringBefore('/')), it.substringAfter('/', "32").toInt())
        }
        each(addresses) { address, bits -> builder.addAddress(address, bits) }
        each(routes) { address, bits -> builder.addRoute(address, bits) }
        each(dns) { address, _ -> builder.addDnsServer(address) }
        if (Build.VERSION.SDK_INT >= 29) builder.setMetered(false)
        for (name in runCatching { runBlocking { outside?.await() } }.getOrNull() ?: Apps.outside(this)) {
            try {
                builder.addDisallowedApplication(name)
            } catch (_: PackageManager.NameNotFoundException) {
            }
        }
        val opened = try {
            builder.establish()
        } catch (e: Exception) {
            Log.w("maple", "establish: ${e.message}")
            null
        } ?: return -1
        tunnel?.close()
        tunnel = opened
        return opened.fd
    }

    override fun networks(): String = networks.list()
    override fun watchNetwork(watcher: NetworkWatcher?) = networks.watch(watcher)

    companion object {
        const val START = "org.maplevpn.app.START"
        const val STOP = "org.maplevpn.app.STOP"
        const val RESTART = "org.maplevpn.app.RESTART"
        private val CODES = setOf("permission", "network", "link", "disabled", "server")

        /** Trying again later does not help. */
        private val FINAL = setOf("permission", "link", "disabled")
    }
}
