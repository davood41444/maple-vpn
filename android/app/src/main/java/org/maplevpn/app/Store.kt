package org.maplevpn.app

import android.content.Context
import android.content.SharedPreferences
import kotlin.reflect.KProperty

/** The settings of this phone. */
object Store {
    private lateinit var prefs: SharedPreferences

    fun open(context: Context) {
        prefs = context.getSharedPreferences("maple", Context.MODE_PRIVATE)
    }

    /** The personal link, or "" before the first use. */
    var link by Text()

    /** The language the user has chosen, "" = the one of the phone. */
    private var spoken by Text()
    var language: String
        get() = spoken.ifEmpty {
            val phone = Words.ofPhone()
            // versions before 1.7 knew only two languages and wrote down which one they had taken
            when (prefs.getString("language", "")) { "fa" -> "fa"; "en" -> if (phone == "fa") "en" else phone; else -> phone }
        }
        set(value) { spoken = value }

    /** The user switched the VPN on: start it again after a reboot or an update. */
    var wanted by Flag(false)
    var startWithPhone by Flag(true)

    /** The emergency mode for text messages is on. It ends when the user disconnects or goes back to normal. */
    var text by Flag(false)

    /** Iranian sites go around the VPN. */
    var localSkip by Flag(true)

    /** Every link the user has added, see [Servers]. */
    var servers by Text()

    /** Chosen exit country, "" = automatic. */
    var prefer by Text()

    /** One path chosen by hand, "path:" and its name. It counts more than the country. "" = automatic. */
    var pin by Text()

    /** How the last installation of an update went, for the report. */
    var installed by Text()

    /** Changes to the automatic list of apps that stay outside the VPN. */
    var appsOutside by Names()
    var appsInside by Names()

    var askedNotifications by Flag(false)
    var batteryLater by Number()
    var updateChecked by Number()
    var seenNotice by Text()

    /** The new version of which a notification has told. */
    var toldUpdate by Text()
    var toldUpdateAt by Number()

    /** The link of the page about Telegram that the user has seen or put off. A new link is offered again. */
    var seenTelegram by Text()

    private class Text {
        operator fun getValue(owner: Store, key: KProperty<*>): String = prefs.getString(key.name, "")!!
        operator fun setValue(owner: Store, key: KProperty<*>, value: String) = prefs.edit().putString(key.name, value).apply()
    }

    private class Flag(private val default: Boolean) {
        operator fun getValue(owner: Store, key: KProperty<*>): Boolean = prefs.getBoolean(key.name, default)
        operator fun setValue(owner: Store, key: KProperty<*>, value: Boolean) = prefs.edit().putBoolean(key.name, value).apply()
    }

    private class Number {
        operator fun getValue(owner: Store, key: KProperty<*>): Long = prefs.getLong(key.name, 0)
        operator fun setValue(owner: Store, key: KProperty<*>, value: Long) = prefs.edit().putLong(key.name, value).apply()
    }

    private class Names {
        operator fun getValue(owner: Store, key: KProperty<*>): Set<String> = prefs.getStringSet(key.name, emptySet())!!.toSet()
        operator fun setValue(owner: Store, key: KProperty<*>, value: Set<String>) = prefs.edit().putStringSet(key.name, value).apply()
    }
}
