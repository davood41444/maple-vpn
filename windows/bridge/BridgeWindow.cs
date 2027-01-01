using System;
using System.Collections.Generic;
using System.Globalization;
using System.Linq;
using System.Runtime.InteropServices;
using System.Windows;
using System.Windows.Automation;
using System.Windows.Controls;
using System.Windows.Interop;
using System.Windows.Media;
using System.Windows.Media.Imaging;
using System.Windows.Shell;
using System.Windows.Threading;

namespace Maple
{
    /// <summary>One page: the leaf and the state, and below it the code or the wishes of the people at this computer.</summary>
    class BridgeWindow : Window
    {
        static readonly Dictionary<string, (string fa, string en)> Texts = new Dictionary<string, (string, string)>
        {
            ["other"] = ("English", "فارسی"),
            ["missing"] = ("سرویس پل روشن نیست", "The bridge service is not running"), ["missingMore"] = ("کامپیوتر را یک بار خاموش و روشن کنید. اگر درست نشد، برنامه را دوباره نصب کنید.", "Restart the computer. If that does not help, install the program again."),
            ["new"] = ("هنوز کدی وارد نشده", "No code yet"), ["newMore"] = ("کد را از صفحه‌ای که برایتان فرستاده‌اند کپی کنید و این دکمه را بزنید.", "Copy the code from the page that was sent to you, then press this button."),
            ["paste"] = ("چسباندن کد", "Paste code"), ["bad"] = ("در حافظه کدی نیست. اول در صفحه «کپی کد» را بزنید.", "There is no code to paste. Press “Copy code” on the page first."),
            ["wait"] = ("پل روشن است", "The bridge is on"), ["waitMore"] = ("منتظر کسی که به آن نیاز داشته باشد. می‌توانید این پنجره را ببندید.", "Waiting for somebody who needs it. You can close this window."),
            ["busy1"] = ("یک نفر وصل است", "One person is connected"), ["busyN"] = ("{0} نفر وصل‌اند", "{0} people are connected"), ["busyMore"] = ("ممنون! می‌توانید این پنجره را ببندید.", "Thank you! You can close this window."),
            ["offline"] = ("در حال وصل‌شدن…", "Connecting…"), ["offlineMore"] = ("اگر طول کشید، اینترنت این کامپیوتر را ببینید.", "If this takes long, check the internet of this computer."),
            ["refused"] = ("این کد دیگر معتبر نیست", "This code is not valid any more"), ["refusedMore"] = ("پل در پنل متوقف یا حذف شده است. یک کد تازه بگیرید.", "The bridge was paused or deleted in the panel. Ask for a new code."),
            ["paused"] = ("پل متوقف است", "The bridge is paused"), ["pausedMore"] = ("تا «ادامه» را نزنید کسی وصل نمی‌شود.", "Nobody can connect until you press “Resume”."),
            ["spent"] = ("حجم این ماه تمام شد", "This month’s data is used up"), ["spentMore"] = ("اول ماه بعد خودش ادامه می‌دهد؛ یا سقف را بالاتر ببرید.", "It goes on by itself next month, or choose a higher limit."),
            ["used"] = ("این ماه {0} از اینترنت شما", "{0} of your internet this month"), ["speed"] = ("حداکثر سرعت", "Highest speed"), ["month"] = ("حداکثر حجم در ماه", "Most data in a month"),
            ["free"] = ("آزاد", "No limit"), ["mbit"] = ("{0} مگابیت", "{0} Mbit/s"), ["gb"] = ("{0} گیگ", "{0} GB"),
            ["awake"] = ("کامپیوتر به خواب نرود", "Keep the computer awake"), ["awakeMore"] = ("پل وقتی کامپیوتر خواب است کار نمی‌کند.", "The bridge does not work while the computer sleeps."),
            ["port"] = ("باز کردن پورت در مودم", "Open a port in the router"), ["portOff"] = ("بعضی اینترنت‌های همراه بدون این به پل نمی‌رسند.", "Some mobile networks cannot reach the bridge without it."),
            ["portWait"] = ("در حال بررسی…", "Checking…"), ["portOpen"] = ("پورت {0} باز است؛ اینترنت‌های همراه سخت‌گیر هم می‌رسند.", "Port {0} is open: strict mobile networks get through too."),
            ["portHeld"] = ("مودم پورت {0} را باز کرد، ولی چیز دیگری جلویش را می‌گیرد: دیوار آتش این کامپیوتر یا یک مودم دوم.", "The router opened port {0}, but something else blocks it: the firewall of this computer, or a second router."),
            ["portShut"] = ("پورت هنوز از بیرون بسته است. در تنظیمات مودم، پورت UDP شمارهٔ {0} را به این کامپیوتر بدهید.", "The port is still closed from outside. In the settings of the router, forward UDP port {0} to this computer."),
            ["pause"] = ("توقف پل", "Pause the bridge"), ["resume"] = ("ادامه", "Resume"), ["change"] = ("کد تازه", "New code"), ["safe"] = ("پل فقط به دو سرور خودمان راه می‌دهد، نه به فایل‌ها و شبکهٔ خانهٔ شما.", "The bridge only leads to our own two servers, not to your files or your home network."),
            ["by"] = ("طراحی و توسعه: Davood", "Designed and developed by Davood"), ["close"] = ("بستن", "Close"), ["minimize"] = ("کوچک کردن", "Minimize"),
        };

        readonly Engine engine;
        readonly Look look;
        readonly Leaf leaf;
        readonly Grid root = new Grid();
        readonly DispatcherTimer clock = new DispatcherTimer { Interval = TimeSpan.FromSeconds(3) };
        readonly StackPanel list = new StackPanel { Margin = new Thickness(24, 0, 24, 18) };
        TextBlock title, more, used, port, error;
        Button pause;
        string language, shown;
        bool missing;
        Dictionary<string, object> state;

        public BridgeWindow(Engine engine, string language)
        {
            this.engine = engine;
            this.language = language ?? (CultureInfo.CurrentUICulture.TwoLetterISOLanguageName == "fa" ? "fa" : "en");
            Title = "Maple Bridge";
            (Width, SizeToContent, ResizeMode) = (460, SizeToContent.Height, ResizeMode.CanMinimize);
            WindowStartupLocation = WindowStartupLocation.CenterScreen;
            WindowStyle = WindowStyle.None;
            WindowChrome.SetWindowChrome(this, new WindowChrome { CaptionHeight = 46, ResizeBorderThickness = new Thickness(0), GlassFrameThickness = new Thickness(0, 0, 0, 1), CornerRadius = new CornerRadius(0) });
            Icon = BitmapFrame.Create(new Uri("pack://application:,,,/maple.ico"));
            UseLayoutRounding = true;
            look = new Look(Resources);
            Resources.MergedDictionaries.Add(new ResourceDictionary { Source = new Uri("pack://application:,,,/Theme.xaml") });
            Background = look.Back;
            SetResourceReference(ForegroundProperty, "Text");
            leaf = new Leaf(look) { Width = 190, Height = 190, HorizontalAlignment = HorizontalAlignment.Center };
            look.Set(Phase.Off);
            Content = root;
            engine.Said += Heard;
            clock.Tick += (s, e) => { if (state == null) Look(); };
            clock.Start();
            Build();
            Look();
        }

        void Look() => engine.Send(new { cmd = "look" }); // makes the connection, the states follow by themselves

        string T(string key, string value = "") => (language == "fa" ? Texts[key].fa : Texts[key].en).Replace("{0}", value);

        string Number(double n, string format = "0") => Digits(n.ToString(format, CultureInfo.InvariantCulture));

        string Digits(string text) => language != "fa" ? text : new string(text.Select(c => c == '.' ? '٫' : c >= '0' && c <= '9' ? (char)('۰' + c - '0') : c).ToArray());

        public void Appear()
        {
            if (WindowState == WindowState.Minimized) WindowState = WindowState.Normal;
            Activate();
        }

        protected override void OnSourceInitialized(EventArgs e)
        {
            base.OnSourceInitialized(e);
            int round = 2, none = unchecked((int)0xFFFFFFFE);
            var handle = new WindowInteropHelper(this).Handle;
            DwmSetWindowAttribute(handle, 33, ref round, 4); // as in the window of the VPN
            DwmSetWindowAttribute(handle, 34, ref none, 4);
        }

        [DllImport("dwmapi.dll")]
        static extern int DwmSetWindowAttribute(IntPtr window, int attribute, ref int value, int size);

        protected override void OnClosed(EventArgs e)
        {
            base.OnClosed(e);
            engine.Quit();
        }

        void Heard(string what, Dictionary<string, object> o)
        {
            switch (what)
            {
                case "bridge":
                    (state, missing) = (o.Object("status"), false);
                    break;
                case "exit":
                    state = null;
                    break;
                case "unreachable":
                    (state, missing) = (null, true);
                    break;
                case "code":
                    error.Text = o.Flag("ok") ? "" : T("bad");
                    error.Visibility = o.Flag("ok") ? Visibility.Collapsed : Visibility.Visible;
                    break;
                default: return;
            }
            Show(false);
        }

        // ------------------------------------------------------------------------------------------ the page

        void Build()
        {
            FontFamily = Maple.Look.Font(language);
            root.Children.Clear();
            root.RowDefinitions.Clear();
            root.RowDefinitions.Add(new RowDefinition { Height = new GridLength(46) });
            root.RowDefinitions.Add(new RowDefinition());
            var bar = new DockPanel { FlowDirection = FlowDirection.LeftToRight };
            foreach (var (icon, text, click) in new (string, string, Action)[] { ("close", T("close"), Close), ("minimize", T("minimize"), () => WindowState = WindowState.Minimized) })
            {
                var b = Ui.Button(this, null, click, "CaptionButton", icon);
                AutomationProperties.SetName(b, text);
                WindowChrome.SetIsHitTestVisibleInChrome(b, true);
                DockPanel.SetDock(b, Dock.Right);
                bar.Children.Add(b);
            }
            var other = Ui.Button(this, T("other"), () => { language = language == "fa" ? "en" : "fa"; Build(); Show(true); }, "LinkButton");
            WindowChrome.SetIsHitTestVisibleInChrome(other, true);
            DockPanel.SetDock(other, Dock.Right);
            bar.Children.Add(other);
            bar.Children.Add(new TextBlock { Text = "Maple Bridge", FontSize = 15, FontWeight = FontWeights.Bold, VerticalAlignment = VerticalAlignment.Center, Margin = new Thickness(24, 0, 0, 0) });
            root.Children.Add(bar);
            Grid.SetRow(list, 1);
            list.FlowDirection = language == "fa" ? FlowDirection.RightToLeft : FlowDirection.LeftToRight;
            root.Children.Add(list);
            Show(true);
        }

        /// <summary>What to say and which colour the window has.</summary>
        (string key, Phase phase) Now()
        {
            if (missing) return ("missing", Phase.Off);
            if (state == null) return ("offline", Phase.Starting);
            if (!state.Flag("code")) return ("new", Phase.Off);
            if (state.Flag("paused")) return ("paused", Phase.Off);
            if (state.Flag("spent")) return ("spent", Phase.Off);
            if (state.Text("state") == "refused") return ("refused", Phase.Off);
            if (state.Text("state") != "waiting") return ("offline", Phase.Searching);
            return (state.Number("phones") == 0 ? "wait" : state.Number("phones") == 1 ? "busy1" : "busyN", Phase.On);
        }

        /// <summary>Builds the page when its parts change, and fills in the numbers.</summary>
        void Show(bool again)
        {
            var (key, phase) = Now();
            string parts = missing ? "missing" : state == null ? shown ?? "none" : !state.Flag("code") ? "new" : key == "refused" ? "refused" : "on";
            look.Set(phase);
            leaf.Show(phase, key.StartsWith("busy") ? 0 : -1, new bool[0], key.StartsWith("busy"));
            if (again || parts != shown) Parts(shown = parts);
            title.Text = T(key, Number(state.Number("phones")));
            more.Text = T(key.StartsWith("busy") ? "busyMore" : key + "More");
            if (used != null) used.Text = T("used", Size(state.Number("used")));
            if (port != null) port.Text = T(state.Flag("reached") ? "portOpen" : !state.Flag("open") ? "portOff" : !state.Flag("looked") ? "portWait" : state.Text("router") == "open" ? "portHeld" : "portShut", Digits(state.Number("port").ToString()));
            if (pause == null) return;
            string does = T(state.Flag("paused") ? "resume" : "pause");
            ((TextBlock)((StackPanel)pause.Content).Children[0]).Text = does;
            AutomationProperties.SetName(pause, does);
        }

        string Size(long bytes) => bytes < 1e9 ? language == "fa" ? Number(bytes / 1e6) + " مگ" : Number(bytes / 1e6) + " MB" : T("gb", Number(bytes / 1e9, bytes < 1e11 ? "0.#" : "0"));

        void Parts(string parts)
        {
            (used, port, pause) = (null, null, null);
            list.Children.Clear();
            list.Children.Add(leaf);
            list.Children.Add(title = Ui.Say("", 22, "black").At(0, 8, 0, 2));
            list.Children.Add(more = Ui.Say("", 14, "", "Soft").At(0, 0, 0, 16));
            title.TextAlignment = more.TextAlignment = TextAlignment.Center;
            error = Ui.Say("", 13.5, "medium").At(0, 10, 0, 0);
            (error.TextAlignment, error.Visibility) = (TextAlignment.Center, Visibility.Collapsed);
            if (parts == "new" || parts == "refused")
            {
                list.Children.Add(Ui.Button(this, T("paste"), Paste, "InkButton", "paste"));
                list.Children.Add(error);
                list.Children.Add(Ui.Say(T("safe"), 13, "", "Soft").At(0, 18, 0, 0));
            }
            if (parts == "on")
            {
                var (speed, most) = (state.Number("speed"), state.Number("most"));
                list.Children.Add(Ui.Card(used = Ui.Say("", 15, "bold").At(0, 9, 0, 12),
                    Ui.Say(T("speed"), 13, "", "Soft").At(0, 0, 0, 4), Choose(new long[] { 20, 50, 0 }, speed, "mbit", v => Set("speed", v)),
                    Ui.Say(T("month"), 13, "", "Soft").At(0, 12, 0, 4), Choose(new long[] { 100, 300, 1000, 0 }, most, "gb", v => Set("most", v)),
                    Ui.Switch(this, T("awake"), T("awakeMore"), state.Flag("awake"), v => Set("awake", v)).At(0, 14, 0, 9),
                    Ui.Switch(this, T("port"), null, state.Flag("open"), v => Set("open", v)).At(0, 5, 0, 0), port = Ui.Say("", 13, "", "Soft").At(0, 0, 0, 9)));
                pause = Ui.Button(this, T("pause"), () => Set("paused", !state.Flag("paused")));
                list.Children.Add(Ui.Pair(Ui.Button(this, T("change"), Paste), pause, 1.6));
                list.Children.Add(error);
            }
            var by = Ui.Say(T("by") + "  ·  " + Digits(Program.Version), 12, "", "Soft").At(0, 16, 0, 0);
            by.TextAlignment = TextAlignment.Center;
            list.Children.Add(by);
        }

        FrameworkElement Choose(long[] values, long now, string unit, Action<long> choose)
        {
            if (!values.Contains(now)) values = values.Concat(new[] { now }).ToArray();
            return Ui.Choice(this, values.Select(v => (v.ToString(), v == 0 ? T("free") : T(unit, Number(v)))).ToArray(), now.ToString(), v => choose(long.Parse(v)));
        }

        void Set(string what, object value)
        {
            if (state == null) return;
            state[what] = value;
            engine.Send(new { cmd = "set", paused = state.Flag("paused"), awake = state.Flag("awake"), open = state.Flag("open"), speed = state.Number("speed"), most = state.Number("most") });
            Show(false);
        }

        void Paste()
        {
            string code = "";
            try { code = Clipboard.GetText().Trim(); }
            catch (Exception) { } // another program holds it at the moment
            if (code.Length > 400) code = "";
            engine.Send(new { cmd = "code", code });
        }
    }
}
