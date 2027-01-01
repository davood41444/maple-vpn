package org.maplevpn.app

import kotlinx.coroutines.flow.MutableStateFlow
import org.json.JSONObject
import vpn.maple.mobile.Mobile

data class Account(
    val name: String, val used: Long, val quota: Long, val expire: Long,
    val sites: Map<String, Map<String, String>>, val notice: Map<String, String>, val prefer: String, val fetched: Long,
    /** The servers of somebody else: there is no panel behind them. */
    val foreign: Boolean, val host: String,
    /** Gives Telegram a way without the VPN, or "". The engine has checked it. */
    val telegram: String,
    /** There is an emergency mode for text messages. */
    val text: Boolean,
    /** The paths by name, for choosing one before connecting. Nothing is measured yet. */
    val paths: List<PathInfo>,
)

/** The profile behind the user's link. All functions except [load] use the network: call them off the main thread. */
object Subscription {
    val account = MutableStateFlow<Account?>(null)

    fun load() {
        Servers.load()
        account.value = Mobile.profile().takeIf { it.isNotEmpty() }?.let { parse(JSONObject(it)) }
        // the engine of older versions did not know whose profile it has
        if (Servers.list.value.isEmpty()) account.value?.let {
            runCatching { Mobile.open(Store.link, true) }
            Servers.keep(Store.link, it)
        }
    }

    /** Makes another server the one in use. */
    fun open(link: String, cached: Boolean) {
        val now = parse(JSONObject(Mobile.open(link, cached)))
        account.value = now
        Vpn.problem.value = ""
        Servers.keep(link, now)
    }

    /** The first settings after an update of the app: they bring what it did not know before, so they are used at once. */
    @Volatile var renewed = false

    /** Fails with a short code: link, disabled, network or server. True when the connection settings changed. */
    fun fetch(link: String = Store.link, direct: Boolean = false): Boolean {
        val old = account.value?.fetched == 0L
        val answer = JSONObject(Mobile.fetch(link, direct))
        val now = parse(answer.getJSONObject("profile"))
        if (link != Store.link) return false // the user has changed to another server meanwhile
        account.value = now
        Servers.keep(link, now)
        if (Vpn.problem.value in Vpn.refused) Vpn.problem.value = ""
        if (Vpn.choice.isEmpty()) Mobile.prefer(now.prefer)
        val changed = answer.getBoolean("changed")
        if (changed && old) renewed = true
        return changed
    }

    fun siteName(site: String, language: String = Store.language): String =
        account.value?.sites?.get(site)?.let { it[language] ?: it["en"] } ?: site

    private fun parse(o: JSONObject): Account {
        fun texts(x: JSONObject?) = x?.keys()?.asSequence()?.associateWith { x.optString(it) } ?: emptyMap()
        val sites = o.optJSONObject("sites")
        val paths = o.optJSONArray("paths")
        return Account(
            o.optString("name"), o.optLong("used"), o.optLong("quota"), o.optLong("expire"),
            sites?.keys()?.asSequence()?.associateWith { texts(sites.optJSONObject(it)) } ?: emptyMap(),
            texts(o.optJSONObject("notice")), o.optString("prefer"), o.optLong("fetched"), o.optBoolean("foreign"), o.optString("host"), o.optString("telegram"), o.optBoolean("has_text"),
            List(paths?.length() ?: 0) { i -> paths!!.getJSONObject(i).let { PathInfo(it.optString("tag"), it.optString("site"), false, false, 0, 0, false) } },
        )
    }
}
