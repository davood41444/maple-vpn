using System;
using System.Collections.Generic;
using System.Globalization;
using System.IO;
using System.Linq;
using System.Text;

namespace Maple
{
    /// <summary>Every text of the app in one language. The phone app has the same ones: they are in the folder words of the
    /// project. A text for this app alone ends in ".pc" there.</summary>
    class Words
    {
        /// <summary>The languages of the app, by the names they have for themselves.</summary>
        public static readonly (string key, string text)[] Languages = { ("en", "English"), ("fa", "فارسی"), ("az", "Azərbaycanca"), ("tr", "Türkçe"), ("ru", "Русский"), ("zh", "中文") };

        static readonly Dictionary<string, Words> Known = new Dictionary<string, Words>();
        static readonly Dictionary<string, object> English = Read("en");
        readonly string code;
        readonly Dictionary<string, object> texts;
        public readonly bool Rtl;

        public static Words Of(string language)
        {
            if (!Known.TryGetValue(language, out var w)) Known[language] = w = new Words(Languages.Any(l => l.key == language) ? language : "en");
            return w;
        }

        /// <summary>The language of Windows if the app speaks it, else English.</summary>
        public static string OfWindows()
        {
            string own = CultureInfo.CurrentUICulture.TwoLetterISOLanguageName;
            return Languages.Any(l => l.key == own) ? own : "en";
        }

        static Dictionary<string, object> Read(string language)
        {
            using (var r = new StreamReader(typeof(Words).Assembly.GetManifestResourceStream(language + ".json"), Encoding.UTF8)) return Json.Parse(r.ReadToEnd());
        }

        Words(string language)
        {
            code = language;
            texts = Read(language);
            Rtl = language == "fa";
            foreach (var f in GetType().GetFields().Where(f => f.FieldType == typeof(string)))
                f.SetValue(this, Say(char.ToLowerInvariant(f.Name[0]) + f.Name.Substring(1)));
            sizes = Say("sizes").Split(' ');
            (perSecond, millis) = (Say("perSecond"), Say("millis"));
        }

        string Say(string key, params string[] values)
        {
            string text = key;
            foreach (var from in new[] { texts, English })
                if (from.TryGetValue(key + ".pc", out var found) || from.TryGetValue(key, out found)) { text = (string)found; break; }
            for (int i = 0; i < values.Length; i++) text = text.Replace("{" + i + "}", values[i]);
            return text;
        }

#pragma warning disable 0649 // the constructor fills them all
        // connection
        public string Off, OffHint, Starting, StartingHint, On, Searching, SearchingHint, MovingHint, HomeBridge, Offline, OfflineHint, Stuck, StuckHint;
        public string Connect, Disconnect, Cancel, Download, Upload, Duration, TrayHint, OpenWindow, Quit;
        // link
        public string Welcome, WelcomeHint, Paste, Next, Checking, Scan, ScanText, Picture;

        // strips
        public string UpdateNow, Installing, GotIt, UpdateLoaded, UpdateImportant;

        // report
        public string Report, ReportTitle, ReportHint, ReportNote, Send, Sending, Sent, NotSent;

        // paths
        public string Paths, PathsHint, InUse, Blocked, Silent, Helping, Slow, Untested, TestAgain, TestPaths, TestServers, TestCost, TestOff, Changes;

        // servers
        public string Servers, Server, ServersHint, OwnServer, ForeignServer, ForeignWarning, AddServer, AddHint, Remove, PathsOff, AutomaticPath, Trying, ByHand, ChosenAway, ExitPinned, RemoveSure;

        // text messages through DNS
        public string TextMode, TextModeHint, TextTitle, TextStarting, TextStuck, TextNow, TextOn, NormalMode;

        // Telegram without the VPN
        public string Telegram, TelegramHint, TelegramReady, TelegramNow, SetUp, TelegramText, TelegramStep1, TelegramStep2, TelegramStep3, OpenTelegram, TelegramOld, TelegramOnly, TelegramMissing, TelegramOnlyMode;

        // settings
        public string Settings, Language, Exit, ExitHint, Automatic, StartWithWindows, StartWithWindowsHint, LocalSkip, LocalSkipHint;
        public string Subscription, Foreign, ForeignReport, Version, CheckUpdate, UpToDate, NoAnswer, Source, SourceHint, Designed, Back, Minimize, CloseWindow;

        public string Through(string site) => Say("through", site);

        /// <summary>"Reality, through Germany"</summary>
        public string Using(string kind, string site) => kind == "" ? Through(site) : Say("using", "\u2068" + (kind == "home" ? HomeBridge : kind) + "\u2069", site);
        public string Problem(string code) => Say(English.ContainsKey("problem." + code) ? "problem." + code : "problem.other");
        public string UpdateReady(string version) => Say("updateReady", version);
        public string Updating(string percent) => Say("updating", percent);
        public string NearlyUsed(string left) => Say("nearlyUsed", left);
        public string EndsSoon(string date) => Say("endsSoon", date);
        public string Fastest(string speed) => Say("fastest", speed);
        public string Change(string kind, string why, string from, string to) =>
            Say("change." + (kind == "down" ? "down" : new[] { "chosen", "first", "faster", "slow" }.Contains(why) ? why : "lost"), from, to);
        public string ServersCount(int n) => n == 1 ? Say("serversOne") : Say("serversCount", Number(n));
        public string Total(string used, string quota) => quota == null ? Say("usageTotal", used) : Say("usage", used, quota);
        public string Usage(string used, string quota) => quota == null ? Say("usageFree", used) : Say("usage", used, quota);
        public string Until(string date) => date == null ? Say("untilNone") : Say("until", date);

        // numbers and dates
        readonly string[] sizes;
        readonly string perSecond, millis;

        public string Number(long n) => Digits(n.ToString(CultureInfo.InvariantCulture));
        public string Release(string version) => string.Join(".", version.Split('.').Select(Digits)); // 1.0.2 keeps its dots in Persian

        public string Size(long bytes)
        {
            double value = bytes;
            int i = 0;
            while (value >= 1000 && i < sizes.Length - 1) { value /= 1000; i++; }
            return Digits(value.ToString(i == 0 || value >= 100 ? "0" : "0.0", CultureInfo.InvariantCulture)) + " " + sizes[i];
        }

        public string Speed(long perSecond) => (perSecond < 1000 ? Digits("0") + " " + sizes[1] : Size(perSecond)) + this.perSecond;
        public string Ping(long ms) => Number(ms) + " " + millis;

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

        /// <summary>The digits and the decimal sign of the language.</summary>
        public string Digits(string text) => code == "en" || code == "zh" ? text : code != "fa" ? text.Replace('.', ',')
            : new string(text.Select(c => c >= '0' && c <= '9' ? (char)('۰' + (c - '0')) : c == '.' ? '٫' : c).ToArray());

        static readonly string[] Months = { "فروردین", "اردیبهشت", "خرداد", "تیر", "مرداد", "شهریور", "مهر", "آبان", "آذر", "دی", "بهمن", "اسفند" };

        public string Date(long unix)
        {
            var t = DateTimeOffset.FromUnixTimeSeconds(unix).LocalDateTime;
            if (code == "zh") return t.ToString("yyyy年M月d日", CultureInfo.InvariantCulture);
            if (code != "fa") return t.ToString("d MMMM yyyy", code == "en" ? CultureInfo.InvariantCulture : CultureInfo.GetCultureInfo(code == "az" ? "az-Latn-AZ" : code == "tr" ? "tr-TR" : "ru-RU"));
            var c = new PersianCalendar();
            return Number(c.GetDayOfMonth(t)) + " " + Months[c.GetMonth(t) - 1] + " " + Number(c.GetYear(t));
        }
    }
}
