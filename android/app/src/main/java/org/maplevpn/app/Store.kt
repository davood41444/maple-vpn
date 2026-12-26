package org.maplevpn.app

import android.content.Context
import android.content.SharedPreferences
import java.util.Locale
import java.util.TimeZone
import kotlin.reflect.KProperty

/** The settings of this phone. */
object Store {
    private lateinit var prefs: SharedPreferences

    fun open(context: Context) {
        prefs = context.getSharedPreferences("maple", Context.MODE_PRIVATE)
        if (language.isEmpty()) {
            val persian = Locale.getDefault().language == "fa" || TimeZone.getDefault().id == "Asia/Tehran"
            language = if (persian) "fa" else "en"
        }
    }

    /** The personal link, or "" before the first use. */
    var link by Text()
    var language by Text()

    /** The user switched the VPN on: start it again after a reboot or an update. */
    var wanted by Flag(false)
    var startWithPhone by Flag(true)

    /** Iranian sites go around the VPN. */
    var localSkip by Flag(true)

    /** Every link the user has added, see [Servers]. */
    var servers by Text()

    /** Chosen exit country, "" = automatic. */
    var prefer by Text()

    /** One path chosen by hand, "path:" and its name. It counts more than the country. "" = automatic. */
    var pin by Text()

    /** Changes to the automatic list of apps that stay outside the VPN. */
    var appsOutside by Names()
    var appsInside by Names()

    var askedNotifications by Flag(false)
    var batteryLater by Number()
    var updateChecked by Number()
    var seenNotice by Text()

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
