package org.maplevpn.app

import android.net.ConnectivityManager
import androidx.core.content.getSystemService
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.isActive
import kotlinx.coroutines.launch
import org.json.JSONObject
import vpn.maple.mobile.Mobile
import vpn.maple.mobile.NetworkWatcher
import vpn.maple.mobile.Platform

/** Measures servers and their paths while the VPN is off. Connecting ends it. */
object Trial {
    /** [problem]: a code of [Words.problem] when there was nothing to measure. */
    data class Result(val paths: List<PathInfo>, val running: Boolean, val problem: String = "", val time: Long = System.currentTimeMillis()) {
        val best get() = paths.filter { it.alive }.minByOrNull { it.ping }
    }

    /** The results by the link of their server. */
    val results = MutableStateFlow<Map<String, Result>>(emptyMap())
    val running = MutableStateFlow(false)
    private val scope = CoroutineScope(SupervisorJob() + Dispatchers.IO)
    private var job: Job? = null

    /** One server after the other. [speed]: also how fast the paths are, else only whether they answer. */
    @Synchronized
    fun start(links: List<String>, speed: Boolean) {
        if (running.value || links.isEmpty() || Vpn.status.value.phase != Phase.Off) return
        running.value = true
        results.value = links.associateWith { Result(emptyList(), true) }
        job = scope.launch {
            val phone = Phone()
            try {
                for (link in links) if (isActive) measure(phone, link, speed)
            } finally {
                phone.networks.close()
                results.update { all -> all.filterValues { !it.running } } // those that were not reached
                running.value = false
            }
        }
    }

    fun stop() {
        job?.cancel()
        scope.launch { Mobile.stopTest() }
    }

    /** What was measured long ago, perhaps in another Wi-Fi, helps nobody. */
    fun tidy() {
        if (!running.value) results.update { all -> all.filterValues { System.currentTimeMillis() - it.time < 10 * 60_000 } }
    }

    private suspend fun measure(phone: Platform, link: String, speed: Boolean) {
        fun paths() = Vpn.paths(JSONObject(Mobile.testStatus()))
        var begun = false
        val watch = scope.launch {
            delay(250)
            while (isActive) {
                val now = paths()
                if (begun && isActive) results.update { if (it[link]?.running == true) it + (link to Result(now, true)) else it }
                begun = true // the first look may still find the server before
                delay(250)
            }
        }
        val problem = runCatching { Mobile.test(phone, link, speed) }.exceptionOrNull()?.message.orEmpty()
        watch.cancel()
        watch.join()
        results.update {
            if (problem == "stopped" || problem == "connected") it - link
            else it + (link to Result(if (problem.isEmpty()) paths() else emptyList(), false, problem))
        }
    }

    /** The phone as the engine needs it without the VPN. */
    private class Phone : Platform {
        val networks = Networks(App.self.getSystemService<ConnectivityManager>()!!)
        override fun protect(fd: Int) = true
        override fun openTun(mtu: Int, addresses: String, routes: String, dns: String) = -1
        override fun networks(): String = networks.list()
        override fun watchNetwork(watcher: NetworkWatcher?) = networks.watch(watcher)
        override fun changed() {}
    }
}
