package org.maplevpn.app

import android.content.Context
import android.content.Intent
import android.net.VpnService
import androidx.core.content.ContextCompat
import kotlinx.coroutines.flow.MutableStateFlow
import org.json.JSONObject
import vpn.maple.mobile.Mobile

enum class Phase { Off, Starting, On, Searching }

data class PathInfo(
    val tag: String, val site: String, val alive: Boolean, val active: Boolean,
    /** [speed]: the best real download of the last minutes, in KB/s. */
    val ping: Int, val speed: Int, val resting: Boolean,
    /** It has been tried since the start. */
    val tested: Boolean = true,
    /** No answer several times in a row. Not [alive] alone only means: no answer last time. */
    val closed: Boolean = false,
    /** Carries connections next to the active path. */
    val helps: Boolean = false,
) {
    /** The same server reached over another address is the same path to the user. */
    val family get() = tag.substringBefore('~')
}

data class Change(val time: Long, val kind: String, val from: String, val to: String, val why: String)

data class Status(
    val phase: Phase = Phase.Off,
    val site: String = "",
    val path: String = "",
    /** The protocol of [path] by its usual name, "home" for a bridge at somebody's home. */
    val kind: String = "",
    /** Connected, but the path is being changed at this moment. */
    val moving: Boolean = false,
    val ping: Int = 0,
    val started: Long = 0,
    val down: Long = 0,
    val up: Long = 0,
    val offline: Boolean = false,
    /** The emergency mode: only text messages, inside of DNS questions. */
    val text: Boolean = false,
    val paths: List<PathInfo> = emptyList(),
    val changes: List<Change> = emptyList(),
    /** When this was read. Without it a quiet connection would look the same every second and the clock would stand still. */
    val time: Long = 0,
) {
    /** What the screen shows: it is only green while the connection can be used. */
    val face get() = if (moving && phase == Phase.On) Phase.Searching else phase
}

/** What the screens, the notification and the tile show about the connection. */
object Vpn {
    val status = MutableStateFlow(Status())

    /** The app is on the screen. */
    @Volatile
    var watched = false

    /** Why the VPN could not start, or no path lets it in: permission, network, link, disabled, server or engine. */
    val problem = MutableStateFlow("")

    /** What the user prefers: one path, a country, or "" for automatic. */
    val choice get() = Store.pin.ifEmpty { Store.prefer }

    /** Chooses one path by hand, "" = automatic. It counts at once, without a new connection to the phone. */
    fun choosePath(family: String) {
        Store.pin = if (family.isEmpty()) "" else "path:$family"
        Mobile.prefer(choice.ifEmpty { Subscription.account.value?.prefer.orEmpty() })
    }

    /** What only the owner of the server can change. */
    val refused = setOf("link", "disabled")

    /** Reads the state of the engine. [changes] also asks for the list of recent path changes. */
    fun refresh(changes: Boolean = false): Status {
        val before = status.value
        val now = if (!Mobile.running()) {
            if (before.phase == Phase.Starting) before else Status()
        } else {
            parse(JSONObject(Mobile.status(changes)), changes, before)
        }
        if (now.phase == Phase.On && before.phase != Phase.On && problem.value in refused) problem.value = "" // it lets us in again
        status.value = now
        return now
    }

    fun starting() {
        problem.value = ""
        status.value = Status(Phase.Starting, text = Store.text)
    }

    fun stopped(reason: String = "") {
        problem.value = reason
        status.value = Status()
    }

    private fun parse(o: JSONObject, withChanges: Boolean, before: Status): Status {
        val events = o.optJSONArray("events")
        val net = o.optString("net")
        return Status(
            phase = when (o.optString("state")) {
                "on" -> Phase.On
                "searching" -> Phase.Searching
                else -> Phase.Starting
            },
            site = o.optString("site"),
            path = o.optString("path"),
            kind = o.optString("kind"),
            moving = o.optBoolean("moving"),
            ping = o.optInt("ping"),
            started = Mobile.started(),
            down = o.optLong("down"),
            up = o.optLong("up"),
            offline = net == "none",
            text = o.optBoolean("text"),
            paths = paths(o),
            changes = if (!withChanges) before.changes else List(events?.length() ?: 0) { i ->
                val e = events!!.getJSONObject(i)
                Change(e.optLong("t"), e.optString("k"), e.optString("from"), e.optString("to"), e.optString("why"))
            }.reversed(),
            time = System.currentTimeMillis() / 1000,
        )
    }

    fun paths(o: JSONObject): List<PathInfo> {
        val a = o.optJSONArray("paths")
        return List(a?.length() ?: 0) { i ->
            val p = a!!.getJSONObject(i)
            PathInfo(p.getString("tag"), p.optString("site"), p.optBoolean("alive"), p.optBoolean("active"), p.optInt("ping"), p.optInt("real"), p.optBoolean("rest"), p.optLong("seen") > 0, p.optBoolean("closed"), p.optBoolean("helps"))
        }
    }

    /** Null when the user has already allowed this app to be the VPN. */
    fun permission(context: Context): Intent? = VpnService.prepare(context)

    fun ready(context: Context) = Store.link.isNotEmpty() && permission(context) == null

    fun start(context: Context) {
        if (status.value.phase == Phase.Off) starting()
        ContextCompat.startForegroundService(context, Intent(context, MapleVpnService::class.java).setAction(MapleVpnService.START))
    }

    /** The user ends the connection. A path chosen by hand was for this one; a country stays chosen. */
    fun release() {
        Store.wanted = false
        Store.text = false
        if (status.value.phase == Phase.On || status.value.phase == Phase.Searching) Store.pin = ""
    }

    fun stop(context: Context) {
        release()
        if (Mobile.running() || status.value.phase != Phase.Off) {
            context.startService(Intent(context, MapleVpnService::class.java).setAction(MapleVpnService.STOP))
        }
    }

    /** Applies settings that only count when the VPN interface is created. */
    fun restart(context: Context) {
        if (Mobile.running()) {
            context.startService(Intent(context, MapleVpnService::class.java).setAction(MapleVpnService.RESTART))
        }
    }
}
