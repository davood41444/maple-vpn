package org.maplevpn.app

import android.os.LocaleList
import org.json.JSONObject
import java.text.DateFormat
import java.util.Calendar
import java.util.Date
import java.util.Locale
import java.util.TimeZone
import kotlin.reflect.KProperty

/** The languages of the app, by the names they have for themselves. */
val LANGUAGES = listOf("en" to "English", "fa" to "فارسی", "az" to "Azərbaycanca", "tr" to "Türkçe", "ru" to "Русский", "zh" to "中文")

/** Every text of the app in one language. The Windows app has the same ones: they are in the folder words of the project. */
class Words private constructor(private val code: String) {
    private val texts = read(code)
    val rtl = code == "fa"

    private object Text {
        operator fun getValue(owner: Words, key: KProperty<*>) = owner.say(key.name)
    }

    private fun say(key: String, vararg values: String): String {
        var text = texts.optString(key).ifEmpty { if (code == "en" || texts.has(key)) "" else of("en").say(key) }
        values.forEachIndexed { i, value -> text = text.replace("{$i}", value) }
        return text
    }

    // connection
    val off by Text
    val offHint by Text
    val starting by Text
    val startingHint by Text
    val on by Text
    val searching by Text
    val searchingHint by Text
    val movingHint by Text
    val homeBridge by Text
    val offline by Text
    val offlineHint by Text
    val stuck by Text
    val stuckHint by Text
    val connect by Text
    val disconnect by Text
    val download by Text
    val upload by Text
    val duration by Text
    val notificationName by Text

    // first use
    val welcome by Text
    val welcomeHint by Text
    val linkLabel by Text
    val paste by Text
    val next by Text
    val checking by Text
    val scan by Text
    val scanText by Text
    val picture by Text
    val cameraNeeded by Text
    val replaceTitle by Text
    val replace by Text
    val cancel by Text

    // strips on the main screen
    val updateNow by Text
    val installing by Text
    val scanHint by Text
    val updates by Text
    val updateLoaded by Text
    val updateImportant by Text
    val battery by Text
    val allow by Text
    val later by Text
    val gotIt by Text

    // report
    val report by Text
    val reportTitle by Text
    val reportHint by Text
    val reportNote by Text
    val send by Text
    val sending by Text
    val sent by Text
    val notSent by Text

    // paths
    val paths by Text
    val pathsHint by Text
    val inUse by Text
    val blocked by Text
    val silent by Text
    val helping by Text
    val slow by Text
    val untested by Text
    val testAgain by Text
    val testPaths by Text
    val testServers by Text
    val testCost by Text
    val testOff by Text
    val changes by Text

    // servers
    val servers by Text
    val server by Text
    val serversHint by Text
    val ownServer by Text
    val foreignServer by Text
    val foreignWarning by Text
    val addServer by Text
    val addHint by Text
    val remove by Text
    val removeText by Text
    val pathsOff by Text
    val automaticPath by Text
    val trying by Text
    val byHand by Text
    val chosenAway by Text
    val exitPinned by Text

    // text messages through DNS
    val textMode by Text
    val textModeHint by Text
    val textTitle by Text
    val textStarting by Text
    val textStuck by Text
    val textNow by Text
    val textOn by Text
    val normalMode by Text

    // Telegram without the VPN
    val telegram by Text
    val telegramOnlyMode by Text
    val telegramHint by Text
    val telegramReady by Text
    val telegramNow by Text
    val setUp by Text
    val telegramText by Text
    val telegramStep1 by Text
    val telegramStep2 by Text
    val telegramStep3 by Text
    val openTelegram by Text
    val telegramOld by Text
    val telegramOnly by Text
    val telegramMissing by Text

    // settings
    val settings by Text
    val language by Text
    val exit by Text
    val exitHint by Text
    val automatic by Text
    val startWithPhone by Text
    val startWithPhoneHint by Text
    val localSkip by Text
    val localSkipHint by Text
    val apps by Text
    val appsHint by Text
    val background by Text
    val backgroundHint by Text
    val allowed by Text
    val subscription by Text
    val foreign by Text
    val foreignReport by Text
    val version by Text
    val checkUpdate by Text
    val upToDate by Text
    val noAnswer by Text
    val source by Text
    val sourceHint by Text
    val designed by Text
    val back by Text

    fun through(site: String) = say("through", site)

    /** "Reality, through Germany" */
    fun using(kind: String, site: String) = if (kind.isEmpty()) through(site) else say("using", "\u2068" + kind(kind) + "\u2069", site)
    private fun kind(kind: String) = if (kind == "home") homeBridge else kind
    fun problem(code: String) = say(if (texts.has("problem.$code")) "problem.$code" else "problem.other")
    fun replaceText(host: String) = say("replaceText", host)
    fun updateReady(version: String) = say("updateReady", version)
    fun updating(percent: String) = say("updating", percent)
    fun nearlyUsed(left: String) = say("nearlyUsed", left)
    fun endsSoon(date: String) = say("endsSoon", date)
    fun fastest(speed: String) = say("fastest", speed)
    fun change(c: Change, from: String, to: String) =
        say("change." + if (c.kind == "down") "down" else if (c.why in setOf("chosen", "first", "faster", "slow")) c.why else "lost", from, to)

    fun serversCount(n: Int) = if (n == 1) say("serversOne") else say("serversCount", number(n))
    fun removeTitle(name: String) = say("removeTitle", name)
    fun appsCount(n: Int) = if (n == 0) say("appsNone") else if (n == 1) say("appsOne") else say("appsCount", number(n))
    fun total(used: String, quota: String?) = if (quota == null) say("usageTotal", used) else say("usage", used, quota)
    fun usage(used: String, quota: String?) = if (quota == null) say("usageFree", used) else say("usage", used, quota)
    fun until(date: String?) = if (date == null) say("untilNone") else say("until", date)

    fun title(status: Status) = when {
        status.phase == Phase.Off -> off
        status.face == Phase.On -> if (status.text) textTitle else on
        status.offline -> offline
        status.phase == Phase.Starting -> starting
        else -> searching
    }

    fun number(n: Number) = digits(n.toString())

    /** 1.0.2 keeps its dots in Persian. */
    fun release(version: String) = version.split('.').joinToString(".") { digits(it) }

    /** 1.2 MB; [bytes] in decimal units like every phone shows them. */
    fun size(bytes: Long): String {
        val units = sizes
        var value = bytes.toDouble()
        var i = 0
        while (value >= 1000 && i < units.lastIndex) {
            value /= 1000
            i++
        }
        val text = if (i == 0 || value >= 100) "%.0f" else "%.1f"
        return digits(text.format(Locale.US, value)) + " " + units[i]
    }

    /** Never smaller than kilobytes, so that the figure does not jump between units while nothing happens. */
    fun speed(bytesPerSecond: Long) = (if (bytesPerSecond < 1000) digits("0") + " " + sizes[1] else size(bytesPerSecond)) + perSecond
    fun ping(ms: Int) = number(ms) + " " + millis

    fun time(seconds: Long): String {
        val s = seconds.coerceAtLeast(0)
        val text = if (s >= 3600) "%d:%02d:%02d".format(Locale.US, s / 3600, s / 60 % 60, s % 60) else "%d:%02d".format(Locale.US, s / 60, s % 60)
        return digits(text)
    }

    fun clock(unix: Long): String {
        val c = Calendar.getInstance().apply { time = Date(unix * 1000) }
        return digits("%d:%02d".format(Locale.US, c.get(Calendar.HOUR_OF_DAY), c.get(Calendar.MINUTE)))
    }

    private val sizes = say("sizes").split(' ')
    private val perSecond = say("perSecond") // nothing in Persian: the label says "speed", and with the whole unit it would not fit
    private val millis = say("millis")

    /** The digits and the decimal sign of the language. */
    fun digits(text: String): String = when (code) {
        "fa" -> buildString { for (c in text) append(if (c in '0'..'9') '۰' + (c - '0') else if (c == '.') '٫' else c) }
        "en", "zh" -> text
        else -> text.replace('.', ',')
    }

    fun date(unix: Long): String {
        val date = Date(unix * 1000)
        if (code != "fa") return DateFormat.getDateInstance(DateFormat.LONG, Locale.forLanguageTag(code)).format(date)
        val c = Calendar.getInstance(TimeZone.getDefault()).apply { time = date }
        val (y, m, d) = jalali(c.get(Calendar.YEAR), c.get(Calendar.MONTH) + 1, c.get(Calendar.DAY_OF_MONTH))
        return digits("$d") + " " + MONTHS[m - 1] + " " + digits("$y")
    }

    companion object {
        private val known = HashMap<String, Words>()

        fun of(language: String): Words = synchronized(known) { known.getOrPut(language) { Words(if (LANGUAGES.any { it.first == language }) language else "en") } }

        private fun read(language: String) = JSONObject(App.self.assets.open("$language.json").bufferedReader().use { it.readText() })

        /** The first language of the phone that the app speaks, else English. */
        fun ofPhone(): String {
            val list = LocaleList.getDefault()
            return (0 until list.size()).map { list[it].language }.firstOrNull { l -> LANGUAGES.any { it.first == l } } ?: "en"
        }

        private val MONTHS = listOf("فروردین", "اردیبهشت", "خرداد", "تیر", "مرداد", "شهریور", "مهر", "آبان", "آذر", "دی", "بهمن", "اسفند")

        /** The Persian calendar (valid from 1925 to 2088). */
        fun jalali(year: Int, month: Int, day: Int): Triple<Int, Int, Int> {
            val before = intArrayOf(0, 31, 59, 90, 120, 151, 181, 212, 243, 273, 304, 334)
            val y2 = if (month > 2) year + 1 else year
            var days = 355666 + 365 * year + (y2 + 3) / 4 - (y2 + 99) / 100 + (y2 + 399) / 400 + day + before[month - 1]
            var y = -1595 + 33 * (days / 12053)
            days %= 12053
            y += 4 * (days / 1461)
            days %= 1461
            if (days > 365) {
                y += (days - 1) / 365
                days = (days - 1) % 365
            }
            return if (days < 186) Triple(y, 1 + days / 31, 1 + days % 31) else Triple(y, 7 + (days - 186) / 30, 1 + (days - 186) % 30)
        }
    }
}

fun words(language: String = Store.language): Words = Words.of(language)
