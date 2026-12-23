package org.maplevpn.app

import android.net.ConnectivityManager
import android.net.LinkProperties
import android.net.Network
import android.net.NetworkCapabilities
import android.net.NetworkRequest
import android.os.Build
import android.os.Handler
import android.os.HandlerThread
import org.json.JSONArray
import org.json.JSONObject
import vpn.maple.mobile.NetworkWatcher
import java.net.NetworkInterface

/** Tells the engine which network (Wi-Fi, mobile data) the phone uses beneath the VPN. */
class Networks(private val manager: ConnectivityManager) {
    private val thread = HandlerThread("networks").apply { start() }
    private val handler = Handler(thread.looper)

    @Volatile
    private var watcher: NetworkWatcher? = null
    private var current: Network? = null
    private var listening = false

    private val callback = object : ConnectivityManager.NetworkCallback() {
        override fun onAvailable(network: Network) = moved(network)

        override fun onLinkPropertiesChanged(network: Network, properties: LinkProperties) {
            if (network == current) tell(network)
        }

        override fun onLost(network: Network) {
            if (network == current) moved(null)
        }
    }

    /** Called by the engine when it starts, and with null when it stops. */
    @Synchronized
    fun watch(new: NetworkWatcher?) {
        watcher = new
        if (new == null) {
            stop()
            return
        }
        val active = manager.activeNetwork?.takeUnless { isVpn(it) }
        current = active
        tell(active)
        if (!listening) {
            listening = true
            listen()
        }
    }

    @Synchronized
    fun stop() {
        if (listening) {
            listening = false
            runCatching { manager.unregisterNetworkCallback(callback) }
        }
    }

    fun close() {
        stop()
        thread.quitSafely()
    }

    private fun moved(network: Network?) {
        current = network
        tell(network)
    }

    /**
     * With a VPN on, the "default network" is the VPN itself on Android 9 and later, so the best real network has to be
     * asked for. Below Android 9 the default network is the real one.
     */
    private fun listen() {
        val request = NetworkRequest.Builder()
            .addCapability(NetworkCapabilities.NET_CAPABILITY_INTERNET)
            .addCapability(NetworkCapabilities.NET_CAPABILITY_NOT_RESTRICTED)
            .build() // NOT_VPN is part of every request
        when {
            Build.VERSION.SDK_INT >= 31 -> manager.registerBestMatchingNetworkCallback(request, callback, handler)
            Build.VERSION.SDK_INT >= 28 -> manager.requestNetwork(request, callback, handler)
            Build.VERSION.SDK_INT >= 26 -> manager.registerDefaultNetworkCallback(callback, handler)
            else -> manager.registerDefaultNetworkCallback(callback)
        }
    }

    private fun isVpn(network: Network) =
        manager.getNetworkCapabilities(network)?.hasTransport(NetworkCapabilities.TRANSPORT_VPN) ?: true

    private fun tell(network: Network?) {
        val to = watcher ?: return
        if (network == null) {
            to.changed("", -1, "")
            return
        }
        repeat(10) { // a new network needs a moment until its interface exists
            val properties = manager.getLinkProperties(network)
            val name = properties?.interfaceName
            val index = name?.let { runCatching { NetworkInterface.getByName(it)?.index }.getOrNull() }
            if (index != null) {
                to.changed(name, index, "$network ${properties.dnsServers}")
                return
            }
            Thread.sleep(100)
        }
    }

    /** The list the engine asks for, see `network` in engine/mobile/platform.go. */
    @Suppress("DEPRECATION")
    fun list(): String {
        val interfaces = runCatching { NetworkInterface.getNetworkInterfaces().toList() }.getOrDefault(emptyList())
        val all = JSONArray()
        for (network in manager.allNetworks) {
            val properties = manager.getLinkProperties(network) ?: continue
            val can = manager.getNetworkCapabilities(network) ?: continue
            val real = interfaces.find { it.name == properties.interfaceName } ?: continue
            all.put(
                JSONObject()
                    .put("name", real.name)
                    .put("index", real.index)
                    .put("mtu", runCatching { real.mtu }.getOrDefault(1500))
                    .put(
                        "type",
                        when {
                            can.hasTransport(NetworkCapabilities.TRANSPORT_WIFI) -> "wifi"
                            can.hasTransport(NetworkCapabilities.TRANSPORT_CELLULAR) -> "cellular"
                            can.hasTransport(NetworkCapabilities.TRANSPORT_ETHERNET) -> "ethernet"
                            else -> "other"
                        },
                    )
                    .put("metered", !can.hasCapability(NetworkCapabilities.NET_CAPABILITY_NOT_METERED))
                    .put("internet", can.hasCapability(NetworkCapabilities.NET_CAPABILITY_INTERNET))
                    .put("addrs", JSONArray(real.interfaceAddresses.map { "${it.address.hostAddress?.substringBefore('%')}/${it.networkPrefixLength}" }))
                    .put("dns", JSONArray(properties.dnsServers.mapNotNull { it.hostAddress }))
                    .put("gateways", JSONArray(properties.routes.filter { it.isDefaultRoute }.mapNotNull { it.gateway?.hostAddress })),
            )
        }
        return all.toString()
    }
}
