package org.maplevpn.app

import android.content.Context
import android.content.pm.ApplicationInfo
import android.graphics.drawable.Drawable

/**
 * Apps that stay outside the VPN. Iranian bank, payment and shopping apps refuse a foreign address, so they start on
 * this list; the user can add or remove any app.
 */
object Apps {
    data class Entry(val name: String, val label: String, val outside: Boolean, val icon: Drawable)

    private val iranian = Regex(
        "^(ir\\.|mob\\.banking\\.|com\\.ada\\.mbank|com\\.adpdigital\\.mbs|com\\.samanpr|com\\.sadadpsp|com\\.isc\\.|com\\.tosan\\.|" +
            "com\\.persianswitch|com\\.myirancell|com\\.mydigipay|com\\.zarinpal|com\\.digikala|com\\.farsitel\\.bazaar|cab\\.snapp|" +
            "taxi\\.tap30|com\\.sheypoor|com\\.aparat|com\\.filimo|com\\.torob).*",
    )

    /** Iranian apps that exist to reach something blocked: other Telegram clients, browsers, VPNs. */
    private val needsVpn = Regex("telegra|gram|insta|youtube|whats|twitter|vpn|proxy|browser", RegexOption.IGNORE_CASE)

    private fun byDefault(name: String) = iranian.matches(name) && !needsVpn.containsMatchIn(name)

    private fun isOutside(name: String) = name in Store.appsOutside || name !in Store.appsInside && byDefault(name)

    fun outside(context: Context): List<String> =
        context.packageManager.getInstalledPackages(0).map { it.packageName }.filter { it != context.packageName && isOutside(it) }

    /** Every app with an icon on the home screen, those outside the VPN first. Slow: call it off the main thread. */
    fun list(context: Context): List<Entry> {
        val manager = context.packageManager
        return manager.getInstalledApplications(0)
            .filter { it.packageName != context.packageName }
            .filter { manager.getLaunchIntentForPackage(it.packageName) != null || it.flags and ApplicationInfo.FLAG_SYSTEM == 0 }
            .map { Entry(it.packageName, it.loadLabel(manager).toString(), isOutside(it.packageName), it.loadIcon(manager)) }
            .sortedWith(compareBy({ !it.outside }, { it.label.lowercase() }))
    }

    fun set(name: String, outside: Boolean) {
        val normal = byDefault(name)
        Store.appsOutside = if (outside && !normal) Store.appsOutside + name else Store.appsOutside - name
        Store.appsInside = if (!outside && normal) Store.appsInside + name else Store.appsInside - name
    }
}
