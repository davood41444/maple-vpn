package org.maplevpn.app

import kotlinx.coroutines.flow.MutableStateFlow
import org.json.JSONArray
import org.json.JSONObject
import vpn.maple.mobile.Mobile

/** [name]: how its owner calls it, or its address. [foreign]: not our own subscription. */
data class Server(val link: String, val name: String, val foreign: Boolean)

/** Every link the user has added. Exactly one of them is in use, [Store.link]; only the user changes to another one. */
object Servers {
    val list = MutableStateFlow<List<Server>>(emptyList())

    fun load() {
        list.value = runCatching {
            val a = JSONArray(Store.servers)
            List(a.length()) { a.getJSONObject(it).run { Server(getString("link"), optString("name"), optBoolean("foreign")) } }
        }.getOrDefault(emptyList())
    }

    /** Adds the server in use, or brings its name up to date. */
    fun keep(link: String, account: Account) {
        val now = Server(link, account.name.ifEmpty { account.host }, account.foreign)
        val before = list.value
        save(if (before.any { it.link == link }) before.map { if (it.link == link) now else it } else before + now)
    }

    /** Off the main thread. [cached]: what is stored of it is enough. Fails like [Subscription.fetch]. */
    fun use(link: String, cached: Boolean) {
        Subscription.open(link, cached)
        if (Store.link != link) Store.pin = "" // the paths of the other one
        Store.link = link
    }

    /** The one in use stays, and so does the last subscription of our own: without its link the user could not come back. */
    fun removable(server: Server) = server.link != Store.link && (server.foreign || list.value.count { !it.foreign } > 1)

    fun remove(server: Server) {
        save(list.value - server)
        Mobile.forget(server.link)
    }

    private fun save(servers: List<Server>) {
        if (servers == list.value) return
        list.value = servers
        Store.servers = JSONArray(servers.map { JSONObject().put("link", it.link).put("name", it.name).put("foreign", it.foreign) }).toString()
    }
}
