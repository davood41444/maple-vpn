package org.maplevpn.app

import java.util.Calendar
import java.util.Date
import java.util.TimeZone
import java.util.Locale

/** Every text of the app, in both languages. */
abstract class Words {
    abstract val rtl: Boolean

    // connection
    abstract val off: String
    abstract val offHint: String
    abstract val starting: String
    abstract val startingHint: String
    abstract val on: String
    abstract fun through(site: String): String
    abstract val searching: String
    abstract val searchingHint: String
    abstract val offline: String
    abstract val offlineHint: String
    abstract val stuck: String
    abstract val stuckHint: String
    abstract val connect: String
    abstract val disconnect: String
    abstract val download: String
    abstract val upload: String
    abstract val duration: String
    abstract val notificationName: String

    // problems
    abstract fun problem(code: String): String

    // first use
    abstract val welcome: String
    abstract val welcomeHint: String
    abstract val linkLabel: String
    abstract val paste: String
    abstract val next: String
    abstract val checking: String
    abstract val scan: String
    abstract val scanText: String
    abstract val picture: String
    abstract val cameraNeeded: String
    abstract val replaceTitle: String
    abstract fun replaceText(host: String): String
    abstract val replace: String
    abstract val cancel: String

    // strips on the main screen
    abstract fun updateReady(version: String): String
    abstract val updateNow: String
    abstract fun updating(percent: String): String
    abstract val installing: String
    abstract val scanHint: String
    abstract val battery: String
    abstract val allow: String
    abstract val later: String
    abstract val gotIt: String
    abstract fun nearlyUsed(left: String): String
    abstract fun endsSoon(date: String): String

    // report
    abstract val report: String
    abstract val reportTitle: String
    abstract val reportHint: String
    abstract val reportNote: String
    abstract val send: String
    abstract val sending: String
    abstract val sent: String
    abstract val notSent: String

    // paths
    abstract val paths: String
    abstract val pathsHint: String
    abstract val inUse: String
    abstract fun fastest(speed: String): String
    abstract val blocked: String
    abstract val slow: String
    abstract val untested: String
    abstract val testAgain: String
    abstract val changes: String
    abstract fun change(c: Change, from: String, to: String): String

    // servers
    abstract val servers: String
    abstract val server: String
    abstract val serversHint: String
    abstract fun serversCount(n: String): String
    abstract val ownServer: String
    abstract val foreignServer: String
    abstract val foreignWarning: String
    abstract val addServer: String
    abstract val addHint: String
    abstract val remove: String
    abstract fun removeTitle(name: String): String
    abstract val removeText: String
    abstract val pathsOff: String
    abstract val automaticPath: String
    abstract val trying: String
    abstract val byHand: String
    abstract val chosenAway: String
    abstract val exitPinned: String

    // settings
    abstract val settings: String
    abstract val language: String
    abstract val exit: String
    abstract val exitHint: String
    abstract val automatic: String
    abstract val startWithPhone: String
    abstract val startWithPhoneHint: String
    abstract val localSkip: String
    abstract val localSkipHint: String
    abstract val apps: String
    abstract val appsHint: String
    abstract fun appsCount(n: String): String
    abstract val background: String
    abstract val backgroundHint: String
    abstract val allowed: String
    abstract val subscription: String
    abstract fun usage(used: String, quota: String?): String
    abstract fun until(date: String?): String
    abstract val foreign: String
    abstract val foreignReport: String
    abstract val version: String
    abstract val checkUpdate: String
    abstract val upToDate: String
    abstract val noAnswer: String
    abstract val source: String
    abstract val sourceHint: String
    abstract val designed: String
    abstract val back: String

    abstract fun digits(text: String): String
    abstract fun date(unix: Long): String

    fun title(status: Status) = when {
        status.phase == Phase.Off -> off
        status.phase == Phase.On -> on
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

    protected abstract val sizes: List<String>
    protected abstract val perSecond: String
    protected abstract val millis: String
}

fun words(language: String = Store.language): Words = if (language == "fa") Persian else English

object English : Words() {
    override val rtl = false
    override val off = "Off"
    override val offHint = "Tap Connect, or the leaf"
    override val starting = "Connecting"
    override val startingHint = "Testing the paths to find the fastest one"
    override val on = "Connected"
    override fun through(site: String) = "Through $site"
    override val searching = "Changing path"
    override val searchingHint = "That path stopped answering. Trying the others."
    override val offline = "No internet"
    override val offlineHint = "Turn on Wi-Fi or mobile data. It connects by itself."
    override val stuck = "No open path"
    override val stuckHint = "It keeps trying. Another network, Wi-Fi or mobile data, may work."
    override val connect = "Connect"
    override val disconnect = "Disconnect"
    override val download = "Download"
    override val upload = "Upload"
    override val duration = "Connected for"
    override val notificationName = "Connection"

    override fun problem(code: String) = when (code) {
        "permission" -> "The phone needs your permission to use the VPN. Tap Connect and allow it."
        "bad" -> "Maple cannot use this link. Copy the whole link and paste it again."
        "code" -> "There is no QR code in this picture. Choose a sharp picture that shows the whole code."
        "badcode" -> "Maple cannot use this code. Show the one you were sent."
        "camera" -> "The camera did not start. Another app may be using it. You can go back and open a picture of the code."
        "link" -> "The server does not know this link. Ask for a new one."
        "disabled" -> "This subscription is off or has ended. Tell the person who gave you the link."
        "network" -> "The server did not answer. Check your internet and try again."
        "download" -> "The update could not be downloaded. Try again."
        "install" -> "The phone refused the update. Try again."
        "stopped" -> "The update was not installed. Tap Update again. If Google Play Protect shows a message, tap More details, then Install without scanning."
        "source" -> "The phone does not let Maple install its update yet. Tap Update again, switch on \"Allow from this source\" and come back."
        else -> "It could not start. Try again, and send a report if it happens again."
    }

    override val welcome = "Your link or QR code"
    override val welcomeHint = "Copy the link you were sent and paste it here, or scan its QR code. It is only yours. Links to other servers (vless, vmess, trojan, ss, hysteria2, tuic) work too."
    override val linkLabel = "Your link"
    override val paste = "Paste"
    override val next = "Continue"
    override val checking = "Checking the link"
    override val scan = "Scan code"
    override val scanText = "Hold the QR code in front of the camera."
    override val picture = "Open picture"
    override val cameraNeeded = "The app needs the camera to read the QR code. It uses it for nothing else."
    override val replaceTitle = "Add this server?"
    override fun replaceText(host: String) = "The app will use $host from now on. Your other servers stay in the list."
    override val replace = "Add"
    override val cancel = "Cancel"

    override fun updateReady(version: String) = "Version $version is ready"
    override val updateNow = "Update"
    override fun updating(percent: String) = "Downloading, $percent%"
    override val installing = "Installing"
    override val scanHint = "If Google Play Protect shows a message, tap More details, then Install without scanning."
    override val battery = "Let the app keep running when the screen is off, or the phone may cut the connection."
    override val allow = "Allow"
    override val later = "Not now"
    override val gotIt = "Got it"
    override fun nearlyUsed(left: String) = "$left of your data is left"
    override fun endsSoon(date: String) = "Your subscription ends on $date"

    override val report = "Report issue"
    override val reportTitle = "What is wrong?"
    override val reportHint = "The report has the state of the paths and technical errors. It has no websites and no addresses."
    override val reportNote = "For example: Instagram does not open"
    override val send = "Send report"
    override val sending = "Sending report"
    override val sent = "Report sent"
    override val notSent = "The report was not sent. Try again when you are connected."

    override val paths = "Paths"
    override val pathsHint = "On Automatic the app moves to the fastest path by itself. You can also choose one by hand, while connected."
    override val inUse = "In use"
    override fun fastest(speed: String) = "up to $speed"
    override val blocked = "Blocked"
    override val slow = "Slow"
    override val untested = "Not tested"
    override val testAgain = "Test again"
    override val changes = "Recent changes"
    override fun change(c: Change, from: String, to: String) = when {
        c.kind == "down" -> "Lost the connection"
        c.why == "chosen" -> "Moved to $to, your choice"
        c.why == "first" -> "Connected through $to"
        c.why == "faster" -> "Moved to $to, it was faster"
        c.why == "slow" -> "$from became slow, moved to $to"
        else -> "$from stopped answering, moved to $to"
    }

    override val servers = "Servers"
    override val server = "Server"
    override val serversHint = "Keep several servers here and tap the one you want to use. Maple never changes the server by itself."
    override fun serversCount(n: String) = if (n == "1") "1 server" else "$n servers"
    override val ownServer = "Your Maple subscription"
    override val foreignServer = "Server of somebody else"
    override val foreignWarning = "The owner of a server can see which websites you open. Only use servers of people you trust."
    override val addServer = "Add server"
    override val addHint = "Paste or scan the link of another server: vless, vmess, trojan, ss, hysteria2, tuic, or a second Maple link. The servers you have now stay."
    override val remove = "Remove"
    override fun removeTitle(name: String) = "Remove $name?"
    override val removeText = "You need its link to add it again."
    override val pathsOff = "Connect first. Then you can see the paths and choose one."
    override val automaticPath = "Always the fastest one"
    override val trying = "Trying"
    override val byHand = "your choice"
    override val chosenAway = "The path you chose does not answer now. Another one is in use until it works again."
    override val exitPinned = "You have chosen one path by hand. Choosing here ends that."

    override val settings = "Settings"
    override val language = "Language"
    override val exit = "Exit country"
    override val exitHint = "Websites see you in this country."
    override val automatic = "Automatic"
    override val startWithPhone = "Start with the phone"
    override val startWithPhoneHint = "Connects again after the phone restarts."
    override val localSkip = "Iranian sites without the VPN"
    override val localSkipHint = "Banks and shops in Iran often refuse a foreign address."
    override val apps = "Apps without the VPN"
    override val appsHint = "These apps use the normal internet. Iranian bank and payment apps are chosen for you."
    override fun appsCount(n: String) = if (n == "0") "None" else if (n == "1") "1 app" else "$n apps"
    override val background = "Run in the background"
    override val backgroundHint = "Stops the phone from cutting the connection to save battery."
    override val allowed = "Allowed"
    override val subscription = "Subscription"
    override fun usage(used: String, quota: String?) = if (quota == null) "$used used" else "$used of $quota used"
    override fun until(date: String?) = if (date == null) "No end date" else "Until $date"
    override val foreign = "Server of somebody else. Its owner can see which websites you open."
    override val foreignReport = "A report can only be sent for your own subscription, not for a server of somebody else."
    override val version = "Version"
    override val checkUpdate = "Check for updates"
    override val upToDate = "You have the newest version"
    override val noAnswer = "The server did not answer"
    override val source = "Open source"
    override val sourceHint = "Free software under GPLv3. It contains sing-box."
    override val designed = "Designed and developed by Davood"
    override val back = "Back"

    override fun digits(text: String) = text
    override fun date(unix: Long): String = java.text.DateFormat.getDateInstance(java.text.DateFormat.MEDIUM, Locale.ENGLISH).format(Date(unix * 1000))
    override val sizes = listOf("B", "KB", "MB", "GB", "TB")
    override val perSecond = "/s"
    override val millis = "ms"
}

object Persian : Words() {
    override val rtl = true
    override val off = "خاموش"
    override val offHint = "روی «اتصال» یا خود برگ بزنید"
    override val starting = "در حال وصل شدن"
    override val startingHint = "مسیرها را امتحان می‌کند تا سریع‌ترین را پیدا کند"
    override val on = "وصل است"
    override fun through(site: String) = "از مسیر $site"
    override val searching = "در حال عوض کردن مسیر"
    override val searchingHint = "آن مسیر دیگر جواب نمی‌دهد. مسیرهای دیگر را امتحان می‌کند."
    override val offline = "اینترنت قطع است"
    override val offlineHint = "وای‌فای یا دیتا را روشن کنید. خودش وصل می‌شود."
    override val stuck = "فعلاً هیچ مسیری باز نیست"
    override val stuckHint = "همچنان امتحان می‌کند. شاید با یک اینترنت دیگر، وای‌فای یا دیتا، باز شود."
    override val connect = "اتصال"
    override val disconnect = "قطع اتصال"
    override val download = "سرعت دریافت"
    override val upload = "سرعت ارسال"
    override val duration = "مدت اتصال"
    override val notificationName = "اتصال"

    override fun problem(code: String) = when (code) {
        "permission" -> "گوشی برای VPN از شما اجازه می‌خواهد. روی «اتصال» بزنید و اجازه بدهید."
        "bad" -> "Maple نمی‌تواند از این لینک استفاده کند. کل لینک را کپی کنید و دوباره بچسبانید."
        "code" -> "در این عکس بارکدی پیدا نشد. عکسی واضح انتخاب کنید که کل بارکد در آن باشد."
        "badcode" -> "Maple نمی‌تواند از این بارکد استفاده کند. بارکدی را که برایتان فرستاده‌اند نشان بدهید."
        "camera" -> "دوربین روشن نشد. شاید برنامهٔ دیگری از آن استفاده می‌کند. می‌توانید برگردید و عکس بارکد را انتخاب کنید."
        "link" -> "سرور این لینک را نمی‌شناسد. یک لینک تازه بگیرید."
        "disabled" -> "این اشتراک خاموش یا تمام شده است. به کسی که لینک را داده خبر بدهید."
        "network" -> "سرور جواب نداد. اینترنت را ببینید و دوباره امتحان کنید."
        "download" -> "نسخهٔ جدید دانلود نشد. دوباره امتحان کنید."
        "install" -> "گوشی نسخهٔ جدید را نصب نکرد. دوباره امتحان کنید."
        "stopped" -> "نسخهٔ جدید نصب نشد. دوباره «به‌روزرسانی» را بزنید. اگر پیام «سپر ایمنی Google Play» آمد، اول «جزئیات بیشتر» و بعد «نصب بدون اسکن» را بزنید."
        "source" -> "گوشی هنوز اجازه نمی‌دهد Maple نسخهٔ جدیدش را نصب کند. دوباره «به‌روزرسانی» را بزنید، اجازهٔ نصب از این منبع را روشن کنید و برگردید."
        else -> "روشن نشد. دوباره امتحان کنید و اگر باز هم نشد، گزارش بفرستید."
    }

    override val welcome = "لینک یا بارکد شما"
    override val welcomeHint = "لینکی را که برایتان فرستاده‌اند کپی کنید و اینجا بچسبانید، یا بارکد آن را اسکن کنید. این لینک فقط مال شماست. لینک سرورهای دیگر (vless، vmess، trojan، ss، hysteria2 و tuic) هم کار می‌کند."
    override val linkLabel = "لینک شما"
    override val paste = "چسباندن"
    override val next = "ادامه"
    override val checking = "در حال بررسی لینک"
    override val scan = "اسکن بارکد"
    override val scanText = "بارکد را جلوی دوربین بگیرید."
    override val picture = "عکس بارکد"
    override val cameraNeeded = "برنامه برای خواندن بارکد به دوربین نیاز دارد و برای کار دیگری از آن استفاده نمی‌کند."
    override val replaceTitle = "این سرور اضافه شود؟"
    override fun replaceText(host: String) = "از این به بعد از $host استفاده می‌شود. سرورهای دیگر شما در فهرست می‌مانند."
    override val replace = "اضافه کن"
    override val cancel = "لغو"

    override fun updateReady(version: String) = "نسخهٔ $version آماده است"
    override val updateNow = "به‌روزرسانی"
    override fun updating(percent: String) = "در حال دانلود، $percent٪"
    override val installing = "در حال نصب"
    override val scanHint = "اگر پیام «سپر ایمنی Google Play» آمد، اول «جزئیات بیشتر» و بعد «نصب بدون اسکن» را بزنید."
    override val battery = "اجازه بدهید برنامه با صفحهٔ خاموش هم کار کند، وگرنه شاید گوشی اتصال را قطع کند."
    override val allow = "اجازه می‌دهم"
    override val later = "فعلاً نه"
    override val gotIt = "دیدم"
    override fun nearlyUsed(left: String) = "$left از حجم شما مانده است"
    override fun endsSoon(date: String) = "اشتراک شما $date تمام می‌شود"

    override val report = "گزارش مشکل"
    override val reportTitle = "چه مشکلی هست؟"
    override val reportHint = "در گزارش فقط وضعیت مسیرها و خطاهای فنی هست. اسم سایت‌ها و آدرس‌ها در آن نیست."
    override val reportNote = "مثلاً: اینستاگرام باز نمی‌شود"
    override val send = "فرستادن گزارش"
    override val sending = "در حال فرستادن گزارش"
    override val sent = "گزارش فرستاده شد"
    override val notSent = "گزارش فرستاده نشد. وقتی وصل شدید دوباره امتحان کنید."

    override val paths = "مسیرها"
    override val pathsHint = "در حالت خودکار، برنامه خودش به سریع‌ترین مسیر می‌رود. وقتی وصل هستید، می‌توانید یکی را هم دستی انتخاب کنید."
    override val inUse = "در حال استفاده"
    override fun fastest(speed: String) = "سرعت تا $speed"
    override val blocked = "بسته"
    override val slow = "کُند"
    override val untested = "سنجیده نشده"
    override val testAgain = "دوباره بسنج"
    override val changes = "تغییرهای اخیر"
    override fun change(c: Change, from: String, to: String) = when {
        c.kind == "down" -> "اتصال قطع شد"
        c.why == "chosen" -> "به انتخاب شما به $to رفت"
        c.why == "first" -> "با $to وصل شد"
        c.why == "faster" -> "به $to رفت، چون سریع‌تر بود"
        c.why == "slow" -> "$from کُند شده بود، به $to رفت"
        else -> "$from جواب نمی‌داد، به $to رفت"
    }

    override val servers = "سرورها"
    override val server = "سرور"
    override val serversHint = "می‌توانید چند سرور داشته باشید. روی هر کدام بزنید از همان استفاده می‌شود. Maple هیچ‌وقت خودش سرور را عوض نمی‌کند."
    override fun serversCount(n: String) = "$n سرور"
    override val ownServer = "اشتراک Maple شما"
    override val foreignServer = "سرور شخص دیگر"
    override val foreignWarning = "صاحب هر سرور می‌تواند ببیند چه سایت‌هایی را باز می‌کنید. فقط از سرور کسی استفاده کنید که به او اعتماد دارید."
    override val addServer = "اضافه کردن سرور"
    override val addHint = "لینک یا بارکد سرور دیگری را وارد کنید: vless، vmess، trojan، ss، hysteria2، tuic یا یک لینک دیگر Maple. سرورهای فعلی شما می‌مانند."
    override val remove = "حذف"
    override fun removeTitle(name: String) = "$name حذف شود؟"
    override val removeText = "برای اضافه کردن دوباره‌اش به لینک آن نیاز دارید."
    override val pathsOff = "اول وصل شوید. بعد مسیرها را می‌بینید و می‌توانید یکی را انتخاب کنید."
    override val automaticPath = "همیشه سریع‌ترین مسیر"
    override val trying = "در حال امتحان"
    override val byHand = "انتخاب شما"
    override val chosenAway = "مسیری که انتخاب کرده‌اید الان جواب نمی‌دهد. تا وقتی دوباره کار کند، از مسیر دیگری استفاده می‌شود."
    override val exitPinned = "الان یک مسیر را دستی انتخاب کرده‌اید. با انتخاب کشور، آن کنار گذاشته می‌شود."

    override val settings = "تنظیمات"
    override val language = "زبان"
    override val exit = "کشور خروجی"
    override val exitHint = "سایت‌ها شما را در این کشور می‌بینند."
    override val automatic = "خودکار"
    override val startWithPhone = "روشن شدن با گوشی"
    override val startWithPhoneHint = "بعد از خاموش و روشن شدن گوشی، خودش وصل می‌شود."
    override val localSkip = "سایت‌های ایرانی بدون VPN"
    override val localSkipHint = "بانک‌ها و فروشگاه‌های ایرانی معمولاً با آدرس خارجی باز نمی‌شوند."
    override val apps = "برنامه‌های بدون VPN"
    override val appsHint = "این برنامه‌ها با اینترنت معمولی کار می‌کنند. برنامه‌های بانکی و پرداخت ایرانی از قبل انتخاب شده‌اند."
    override fun appsCount(n: String) = if (n == "۰") "هیچ‌کدام" else "$n برنامه"
    override val background = "کار در پس‌زمینه"
    override val backgroundHint = "نمی‌گذارد گوشی برای صرفه‌جویی باتری، اتصال را قطع کند."
    override val allowed = "اجازه دارد"
    override val subscription = "اشتراک"
    override fun usage(used: String, quota: String?) = if (quota == null) "$used مصرف شده" else "$used از $quota مصرف شده"
    override fun until(date: String?) = if (date == null) "بدون تاریخ پایان" else "تا $date"
    override val foreign = "سرور شخص دیگری است. صاحب آن می‌تواند ببیند چه سایت‌هایی را باز می‌کنید."
    override val foreignReport = "گزارش را فقط برای اشتراک خود Maple می‌شود فرستاد، نه برای سرور شخص دیگر."
    override val version = "نسخه"
    override val checkUpdate = "بررسی نسخهٔ جدید"
    override val upToDate = "آخرین نسخه را دارید"
    override val noAnswer = "سرور جواب نداد"
    override val source = "کد باز"
    override val sourceHint = "نرم‌افزار آزاد با مجوز GPLv3. موتور sing-box در آن است."
    override val designed = "طراحی و توسعه: Davood"
    override val back = "بازگشت"

    override fun digits(text: String): String = buildString {
        for (c in text) append(if (c in '0'..'9') '۰' + (c - '0') else if (c == '.') '٫' else c)
    }

    /** The Persian calendar (valid from 1925 to 2088). */
    override fun date(unix: Long): String {
        val c = Calendar.getInstance(TimeZone.getDefault()).apply { time = Date(unix * 1000) }
        val (y, m, d) = jalali(c.get(Calendar.YEAR), c.get(Calendar.MONTH) + 1, c.get(Calendar.DAY_OF_MONTH))
        return digits("$d") + " " + MONTHS[m - 1] + " " + digits("$y")
    }

    override val sizes = listOf("بایت", "کیلوبایت", "مگابایت", "گیگابایت", "ترابایت")
    override val perSecond = "" // the label says "speed"; with the whole unit it would not fit
    override val millis = "میلی‌ثانیه"

    private val MONTHS = listOf("فروردین", "اردیبهشت", "خرداد", "تیر", "مرداد", "شهریور", "مهر", "آبان", "آذر", "دی", "بهمن", "اسفند")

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
