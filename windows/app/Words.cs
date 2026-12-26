using System;
using System.Globalization;
using System.Linq;

namespace Maple
{
    /// <summary>Every text of the app, in both languages. The phone app says the same things: Words.kt.</summary>
    abstract class Words
    {
        public static Words Of(string language) => language == "fa" ? (Words)new Persian() : new English();

        public bool Rtl;

        // connection
        public string Off, OffHint, Starting, StartingHint, On, Searching, SearchingHint, Offline, OfflineHint, Stuck, StuckHint;
        public string Connect, Disconnect, Cancel, Download, Upload, Duration, TrayHint, OpenWindow, Quit;
        public abstract string Through(string site);

        // problems
        public abstract string Problem(string code);

        // link
        public string Welcome, WelcomeHint, Paste, Next, Checking, Scan, ScanText, Picture;

        // strips
        public string UpdateNow, Installing, GotIt;
        public abstract string UpdateReady(string version);
        public abstract string Updating(string percent);
        public abstract string NearlyUsed(string left);
        public abstract string EndsSoon(string date);

        // report
        public string Report, ReportTitle, ReportHint, ReportNote, Send, Sending, Sent, NotSent;

        // paths
        public string Paths, PathsHint, InUse, Blocked, Slow, Untested, TestAgain, Changes;
        public abstract string Fastest(string speed);
        public abstract string Change(string kind, string why, string from, string to);

        // servers
        public string Servers, Server, ServersHint, OwnServer, ForeignServer, ForeignWarning, AddServer, AddHint, Remove, PathsOff, AutomaticPath, Trying, ByHand, ChosenAway, ExitPinned, RemoveSure;
        public abstract string ServersCount(string n);

        // settings
        public string Settings, Language, Exit, ExitHint, Automatic, StartWithWindows, StartWithWindowsHint, LocalSkip, LocalSkipHint;
        public string Subscription, Foreign, ForeignReport, Version, CheckUpdate, UpToDate, NoAnswer, Source, SourceHint, Designed, Back, Minimize, CloseWindow;
        public abstract string Usage(string used, string quota);
        public abstract string Until(string date);

        public abstract string Digits(string text);
        public abstract string Date(long unix);
        protected string[] Sizes;
        protected string PerSecond, Millis;

        public string Number(long n) => Digits(n.ToString(CultureInfo.InvariantCulture));
        public string Release(string version) => string.Join(".", version.Split('.').Select(Digits)); // 1.0.2 keeps its dots in Persian

        public string Size(long bytes)
        {
            double value = bytes;
            int i = 0;
            while (value >= 1000 && i < Sizes.Length - 1) { value /= 1000; i++; }
            return Digits(value.ToString(i == 0 || value >= 100 ? "0" : "0.0", CultureInfo.InvariantCulture)) + " " + Sizes[i];
        }

        public string Speed(long perSecond) => (perSecond < 1000 ? Digits("0") + " " + Sizes[1] : Size(perSecond)) + PerSecond;
        public string Ping(long ms) => Number(ms) + " " + Millis;

        public string Time(long seconds)
        {
            var t = TimeSpan.FromSeconds(Math.Max(0, seconds));
            return Digits(t.TotalHours >= 1 ? $"{(int)t.TotalHours}:{t.Minutes:00}:{t.Seconds:00}" : $"{t.Minutes}:{t.Seconds:00}");
        }

        public string Clock(long unix)
        {
            var t = DateTimeOffset.FromUnixTimeSeconds(unix).LocalDateTime;
            return Digits($"{t.Hour}:{t.Minute:00}");
        }
    }

    class English : Words
    {
        public English()
        {
            Off = "Off"; OffHint = "Click Connect, or the leaf";
            Starting = "Connecting"; StartingHint = "Testing the paths to find the fastest one";
            On = "Connected"; Searching = "Changing path"; SearchingHint = "That path stopped answering. Trying the others.";
            Offline = "No internet"; OfflineHint = "Check your Wi-Fi or cable. It connects by itself.";
            Stuck = "No open path"; StuckHint = "It keeps trying. Another network may work.";
            Connect = "Connect"; Disconnect = "Disconnect"; Cancel = "Cancel"; Download = "Download"; Upload = "Upload"; Duration = "Connected for";
            TrayHint = "Maple VPN keeps running here. Click the leaf to open it again."; OpenWindow = "Open"; Quit = "Quit";
            Welcome = "Your link or QR code"; WelcomeHint = "Copy the link you were sent and paste it here, or scan its QR code. It is only yours. Links to other servers (vless, vmess, trojan, ss, hysteria2, tuic) work too.";
            Paste = "Paste"; Next = "Continue"; Checking = "Checking the link";
            Scan = "Scan code"; ScanText = "Hold the QR code in front of the camera."; Picture = "Open picture";
            UpdateNow = "Update"; Installing = "Installing"; GotIt = "Got it";
            Report = "Report issue"; ReportTitle = "What is wrong?";
            ReportHint = "The report has the state of the paths and technical errors. It has no websites and no addresses.";
            ReportNote = "For example: Instagram does not open"; Send = "Send report"; Sending = "Sending report"; Sent = "Report sent";
            NotSent = "The report was not sent. Try again when you are connected.";
            Paths = "Paths"; PathsHint = "On Automatic the app moves to the fastest path by itself. You can also choose one by hand, while connected.";
            InUse = "In use"; Blocked = "Blocked"; Slow = "Slow"; Untested = "Not tested"; TestAgain = "Test again"; Changes = "Recent changes";
            Servers = "Servers";
            Server = "Server";
            ServersHint = "Keep several servers here and tap the one you want to use. Maple never changes the server by itself.";
            OwnServer = "Your Maple subscription";
            ForeignServer = "Server of somebody else";
            ForeignWarning = "The owner of a server can see which websites you open. Only use servers of people you trust.";
            AddServer = "Add server";
            AddHint = "Paste or scan the link of another server: vless, vmess, trojan, ss, hysteria2, tuic, or a second Maple link. The servers you have now stay.";
            Remove = "Remove";
            PathsOff = "Connect first. Then you can see the paths and choose one.";
            AutomaticPath = "Always the fastest one";
            Trying = "Trying";
            ByHand = "your choice";
            ChosenAway = "The path you chose does not answer now. Another one is in use until it works again.";
            ExitPinned = "You have chosen one path by hand. Choosing here ends that.";
            RemoveSure = "Remove it?";
            Settings = "Settings"; Language = "Language"; Exit = "Exit country"; ExitHint = "Websites see you in this country."; Automatic = "Automatic";
            StartWithWindows = "Start with Windows"; StartWithWindowsHint = "Connects by itself when you sign in.";
            LocalSkip = "Iranian sites without the VPN"; LocalSkipHint = "Banks and shops in Iran often refuse a foreign address.";
            Subscription = "Subscription"; Foreign = "Server of somebody else. Its owner can see which websites you open."; ForeignReport = "A report can only be sent for your own subscription, not for a server of somebody else.";
            Version = "Version"; CheckUpdate = "Check for updates";
            UpToDate = "You have the newest version"; NoAnswer = "The server did not answer";
            Source = "Open source"; SourceHint = "Free software under GPLv3. It contains sing-box."; Designed = "Designed and developed by Davood";
            Back = "Back"; Minimize = "Minimize"; CloseWindow = "Close";
            Sizes = new[] { "B", "KB", "MB", "GB", "TB" }; PerSecond = "/s"; Millis = "ms";
        }

        public override string Through(string site) => "Through " + site;

        public override string Problem(string code)
        {
            switch (code)
            {
                case "bad": return "Maple cannot use this link. Copy the whole link and paste it again.";
                case "code": return "There is no QR code in this picture. Choose a sharp picture that shows the whole code.";
                case "badcode": return "Maple cannot use this code. Show the one you were sent.";
                case "camera": return "The camera did not start. Another program may be using it. You can go back and open a picture of the code.";
                case "nocamera": return "This computer has no camera. Go back and open a picture of the code.";
                case "cameraoff": return "Windows does not let programs use the camera. Allow it in Settings, Privacy, Camera, or go back and open a picture of the code.";
                case "link": return "The server does not know this link. Ask for a new one.";
                case "disabled": return "This subscription is off or has ended. Tell the person who gave you the link.";
                case "network": return "The server did not answer. Check your internet and try again.";
                case "download": return "The update could not be downloaded. Try again.";
                case "install": return "The new version was not installed. Try again, and choose Yes when Windows asks.";
                case "busy": return "Another user of this computer has Maple VPN open. Close it there first.";
                case "missing": return "A part of the app does not answer. A virus scanner may have removed it. Restart the computer, and install Maple VPN again if that does not help.";
                default: return "It could not start. Try again, and send a report if it happens again.";
            }
        }

        public override string UpdateReady(string version) => "Version " + version + " is ready";
        public override string Updating(string percent) => "Downloading, " + percent + "%";
        public override string NearlyUsed(string left) => left + " of your data is left";
        public override string EndsSoon(string date) => "Your subscription ends on " + date;
        public override string ServersCount(string n) => n == "1" ? "1 server" : n + " servers";
        public override string Fastest(string speed) => "up to " + speed;

        public override string Change(string kind, string why, string from, string to) =>
            kind == "down" ? "Lost the connection" :
            why == "chosen" ? "Moved to " + to + ", your choice" :
            why == "first" ? "Connected through " + to :
            why == "faster" ? "Moved to " + to + ", it was faster" :
            why == "slow" ? from + " became slow, moved to " + to :
            from + " stopped answering, moved to " + to;

        public override string Usage(string used, string quota) => quota == null ? used + " used" : used + " of " + quota + " used";
        public override string Until(string date) => date == null ? "No end date" : "Until " + date;
        public override string Digits(string text) => text;
        public override string Date(long unix) => DateTimeOffset.FromUnixTimeSeconds(unix).LocalDateTime.ToString("d MMMM yyyy", CultureInfo.InvariantCulture);
    }

    class Persian : Words
    {
        public Persian()
        {
            Rtl = true;
            Off = "خاموش"; OffHint = "روی «اتصال» یا خود برگ کلیک کنید";
            Starting = "در حال وصل شدن"; StartingHint = "مسیرها را امتحان می‌کند تا سریع‌ترین را پیدا کند";
            On = "وصل است"; Searching = "در حال عوض کردن مسیر"; SearchingHint = "آن مسیر دیگر جواب نمی‌دهد. مسیرهای دیگر را امتحان می‌کند.";
            Offline = "اینترنت قطع است"; OfflineHint = "وای‌فای یا کابل را ببینید. خودش وصل می‌شود.";
            Stuck = "فعلاً هیچ مسیری باز نیست"; StuckHint = "همچنان امتحان می‌کند. شاید با یک اینترنت دیگر باز شود.";
            Connect = "اتصال"; Disconnect = "قطع اتصال"; Cancel = "لغو"; Download = "سرعت دریافت"; Upload = "سرعت ارسال"; Duration = "مدت اتصال";
            TrayHint = "Maple VPN اینجا کنار ساعت کار می‌کند. برای باز کردنش روی برگ کلیک کنید."; OpenWindow = "باز کردن"; Quit = "خروج";
            Welcome = "لینک یا بارکد شما"; WelcomeHint = "لینکی را که برایتان فرستاده‌اند کپی کنید و اینجا بچسبانید، یا بارکد آن را اسکن کنید. این لینک فقط مال شماست. لینک سرورهای دیگر (vless، vmess، trojan، ss، hysteria2 و tuic) هم کار می‌کند.";
            Paste = "چسباندن"; Next = "ادامه"; Checking = "در حال بررسی لینک";
            Scan = "اسکن بارکد"; ScanText = "بارکد را جلوی دوربین بگیرید."; Picture = "عکس بارکد";
            UpdateNow = "به‌روزرسانی"; Installing = "در حال نصب"; GotIt = "دیدم";
            Report = "گزارش مشکل"; ReportTitle = "چه مشکلی هست؟";
            ReportHint = "در گزارش فقط وضعیت مسیرها و خطاهای فنی هست. اسم سایت‌ها و آدرس‌ها در آن نیست.";
            ReportNote = "مثلاً: اینستاگرام باز نمی‌شود"; Send = "فرستادن گزارش"; Sending = "در حال فرستادن گزارش"; Sent = "گزارش فرستاده شد";
            NotSent = "گزارش فرستاده نشد. وقتی وصل شدید دوباره امتحان کنید.";
            Paths = "مسیرها"; PathsHint = "در حالت خودکار، برنامه خودش به سریع‌ترین مسیر می‌رود. وقتی وصل هستید، می‌توانید یکی را هم دستی انتخاب کنید.";
            InUse = "در حال استفاده"; Blocked = "بسته"; Slow = "کُند"; Untested = "سنجیده نشده"; TestAgain = "دوباره بسنج"; Changes = "تغییرهای اخیر";
            Servers = "سرورها";
            Server = "سرور";
            ServersHint = "می‌توانید چند سرور داشته باشید. روی هر کدام بزنید از همان استفاده می‌شود. Maple هیچ‌وقت خودش سرور را عوض نمی‌کند.";
            OwnServer = "اشتراک Maple شما";
            ForeignServer = "سرور شخص دیگر";
            ForeignWarning = "صاحب هر سرور می‌تواند ببیند چه سایت‌هایی را باز می‌کنید. فقط از سرور کسی استفاده کنید که به او اعتماد دارید.";
            AddServer = "اضافه کردن سرور";
            AddHint = "لینک یا بارکد سرور دیگری را وارد کنید: vless، vmess، trojan، ss، hysteria2، tuic یا یک لینک دیگر Maple. سرورهای فعلی شما می‌مانند.";
            Remove = "حذف";
            PathsOff = "اول وصل شوید. بعد مسیرها را می‌بینید و می‌توانید یکی را انتخاب کنید.";
            AutomaticPath = "همیشه سریع‌ترین مسیر";
            Trying = "در حال امتحان";
            ByHand = "انتخاب شما";
            ChosenAway = "مسیری که انتخاب کرده‌اید الان جواب نمی‌دهد. تا وقتی دوباره کار کند، از مسیر دیگری استفاده می‌شود.";
            ExitPinned = "الان یک مسیر را دستی انتخاب کرده‌اید. با انتخاب کشور، آن کنار گذاشته می‌شود.";
            RemoveSure = "حذف شود؟";
            Settings = "تنظیمات"; Language = "زبان"; Exit = "کشور خروجی"; ExitHint = "سایت‌ها شما را در این کشور می‌بینند."; Automatic = "خودکار";
            StartWithWindows = "روشن شدن با ویندوز"; StartWithWindowsHint = "وقتی وارد ویندوز می‌شوید، خودش وصل می‌شود.";
            LocalSkip = "سایت‌های ایرانی بدون VPN"; LocalSkipHint = "بانک‌ها و فروشگاه‌های ایرانی معمولاً با آدرس خارجی باز نمی‌شوند.";
            Subscription = "اشتراک"; Foreign = "سرور شخص دیگری است. صاحب آن می‌تواند ببیند چه سایت‌هایی را باز می‌کنید."; ForeignReport = "گزارش را فقط برای اشتراک خود Maple می‌شود فرستاد، نه برای سرور شخص دیگر.";
            Version = "نسخه"; CheckUpdate = "بررسی نسخهٔ جدید";
            UpToDate = "آخرین نسخه را دارید"; NoAnswer = "سرور جواب نداد";
            Source = "کد باز"; SourceHint = "نرم‌افزار آزاد با مجوز GPLv3. موتور sing-box در آن است."; Designed = "طراحی و توسعه: Davood";
            Back = "بازگشت"; Minimize = "کوچک کردن"; CloseWindow = "بستن";
            Sizes = new[] { "بایت", "کیلوبایت", "مگابایت", "گیگابایت", "ترابایت" }; PerSecond = ""; Millis = "میلی‌ثانیه";
        }

        public override string Through(string site) => "از مسیر " + site;

        public override string Problem(string code)
        {
            switch (code)
            {
                case "bad": return "Maple نمی‌تواند از این لینک استفاده کند. کل لینک را کپی کنید و دوباره بچسبانید.";
                case "code": return "در این عکس بارکدی پیدا نشد. عکسی واضح انتخاب کنید که کل بارکد در آن باشد.";
                case "badcode": return "Maple نمی‌تواند از این بارکد استفاده کند. بارکدی را که برایتان فرستاده‌اند نشان بدهید.";
                case "camera": return "دوربین روشن نشد. شاید برنامهٔ دیگری از آن استفاده می‌کند. می‌توانید برگردید و عکس بارکد را انتخاب کنید.";
                case "nocamera": return "این کامپیوتر دوربین ندارد. برگردید و عکس بارکد را انتخاب کنید.";
                case "cameraoff": return "ویندوز اجازهٔ دوربین را به برنامه‌ها نداده است. در تنظیمات ویندوز، بخش حریم خصوصی و دوربین، اجازه بدهید یا برگردید و عکس بارکد را انتخاب کنید.";
                case "link": return "سرور این لینک را نمی‌شناسد. یک لینک تازه بگیرید.";
                case "disabled": return "این اشتراک خاموش یا تمام شده است. به کسی که لینک را داده خبر بدهید.";
                case "network": return "سرور جواب نداد. اینترنت را ببینید و دوباره امتحان کنید.";
                case "download": return "نسخهٔ جدید دانلود نشد. دوباره امتحان کنید.";
                case "install": return "نسخهٔ جدید نصب نشد. دوباره امتحان کنید و وقتی ویندوز پرسید، «بله» را بزنید.";
                case "busy": return "کاربر دیگری روی این کامپیوتر Maple VPN را باز گذاشته است. اول آنجا آن را ببندید.";
                case "missing": return "یک بخش برنامه جواب نمی‌دهد. شاید آنتی‌ویروس آن را پاک کرده باشد. کامپیوتر را دوباره روشن کنید و اگر درست نشد، Maple VPN را دوباره نصب کنید.";
                default: return "روشن نشد. دوباره امتحان کنید و اگر باز هم نشد، گزارش بفرستید.";
            }
        }

        public override string UpdateReady(string version) => "نسخهٔ " + version + " آماده است";
        public override string Updating(string percent) => "در حال دانلود، " + percent + "٪";
        public override string NearlyUsed(string left) => left + " از حجم شما مانده است";
        public override string EndsSoon(string date) => "اشتراک شما " + date + " تمام می‌شود";
        public override string ServersCount(string n) => n + " سرور";
        public override string Fastest(string speed) => "سرعت تا " + speed;

        public override string Change(string kind, string why, string from, string to) =>
            kind == "down" ? "اتصال قطع شد" :
            why == "chosen" ? "به انتخاب شما به " + to + " رفت" :
            why == "first" ? "با " + to + " وصل شد" :
            why == "faster" ? "به " + to + " رفت، چون سریع‌تر بود" :
            why == "slow" ? from + " کُند شده بود، به " + to + " رفت" :
            from + " جواب نمی‌داد، به " + to + " رفت";

        public override string Usage(string used, string quota) => quota == null ? used + " مصرف شده" : used + " از " + quota + " مصرف شده";
        public override string Until(string date) => date == null ? "بدون تاریخ پایان" : "تا " + date;
        public override string Digits(string text) => new string(text.Select(c => c >= '0' && c <= '9' ? (char)('۰' + (c - '0')) : c == '.' ? '٫' : c).ToArray());

        static readonly string[] Months = { "فروردین", "اردیبهشت", "خرداد", "تیر", "مرداد", "شهریور", "مهر", "آبان", "آذر", "دی", "بهمن", "اسفند" };

        public override string Date(long unix)
        {
            var t = DateTimeOffset.FromUnixTimeSeconds(unix).LocalDateTime;
            var c = new PersianCalendar();
            return Number(c.GetDayOfMonth(t)) + " " + Months[c.GetMonth(t) - 1] + " " + Number(c.GetYear(t));
        }
    }
}
