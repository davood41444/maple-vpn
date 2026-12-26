using System;
using System.Collections.Generic;
using System.ComponentModel;
using System.Diagnostics;
using System.IO;
using System.Linq;
using System.Runtime.InteropServices;
using System.Text;
using System.Windows;
using System.Windows.Automation;
using System.Windows.Controls;
using System.Windows.Documents;
using System.Windows.Input;
using System.Windows.Interop;
using System.Windows.Media;
using System.Windows.Media.Animation;
using System.Windows.Media.Imaging;
using System.Windows.Shapes;
using System.Windows.Shell;
using System.Windows.Threading;
using Microsoft.Win32;
using Forms = System.Windows.Forms;
using Path = System.IO.Path;

namespace Maple
{
    class PathInfo
    {
        public string Tag, Site;
        public bool Alive, Active, Resting;
        public long Ping, Real; // Real: KB/s of the fastest real download lately
        public string Family => Tag.Split('~')[0]; // the same server over another address is the same path to the user
    }

    class MainWindow : Window
    {
        readonly int testProxy; // > 0: a local proxy instead of the VPN interface, only for tests
        readonly Engine engine;
        readonly Look look;
        readonly Store store = Store.Load();
        readonly Forms.NotifyIcon tray = new Forms.NotifyIcon();
        readonly DispatcherTimer clock = new DispatcherTimer { Interval = TimeSpan.FromSeconds(1) };
        Words w;

        // the connection
        Phase phase = Phase.Off;
        string problem = "", site = "";
        bool wanted, offline;
        long ping, started, down, up;
        List<PathInfo> paths = new List<PathInfo>();
        List<Dictionary<string, object>> changes = new List<Dictionary<string, object>>();
        Dictionary<string, object> account;
        double downRate, upRate;
        DateTime rateAt, searchingSince, asked, looked;
        readonly List<DateTime> crashes = new List<DateTime>();

        // updates
        Dictionary<string, object> offer;
        string updateState = ""; // "", a percentage, "installing" or an error code

        // the screen
        enum Page { Home, Link, Scan, Paths, Settings, Report }
        Page page;
        readonly Grid root = new Grid();
        readonly Water water;
        readonly Leaf leaf;
        Button leafButton;
        ContentControl pane;
        Action refresh = () => { }; // brings the shown page up to date
        TextBlock[] figures;
        FrameworkElement figureRow;

        public MainWindow(Engine engine, int testProxy)
        {
            this.testProxy = testProxy;
            this.engine = engine;
            engine.Said += Heard;
            w = Words.Of(store.Language);
            Title = "Maple VPN";
            Width = 900;
            Height = 580;
            ResizeMode = ResizeMode.CanMinimize;
            WindowStartupLocation = WindowStartupLocation.CenterScreen;
            WindowStyle = WindowStyle.None;
            WindowChrome.SetWindowChrome(this, new WindowChrome { CaptionHeight = 46, ResizeBorderThickness = new Thickness(0), GlassFrameThickness = new Thickness(0, 0, 0, 1), CornerRadius = new CornerRadius(0) });
            Icon = BitmapFrame.Create(new Uri("pack://application:,,,/maple.ico"));
            FontFamily = Look.Font;
            UseLayoutRounding = true;
            TextOptions.SetTextFormattingMode(this, TextFormattingMode.Ideal);
            look = new Look(Resources);
            Resources.MergedDictionaries.Add(new ResourceDictionary { Source = new Uri("pack://application:,,,/Theme.xaml") });
            SetResourceReference(BackgroundProperty, "Ground");
            SetResourceReference(ForegroundProperty, "Text");
            water = new Water(look) { VerticalAlignment = VerticalAlignment.Bottom };
            leaf = new Leaf(look);
            look.Set(phase);
            Content = root;

            tray.Text = "Maple VPN";
            tray.MouseClick += (s, e) => { if (e.Button == Forms.MouseButtons.Left) Appear(); };
            tray.BalloonTipClicked += (s, e) => Appear();
            clock.Tick += (s, e) => EverySecond();
            clock.Start();
            KeyDown += (s, e) => { if (e.Key == Key.Escape && page == Page.Scan) Go(Page.Link); else if (e.Key == Key.Escape && page != Page.Home && store.Link != "") Go(Page.Home); };
            // the camera must not stay on when nobody sees the window
            StateChanged += (s, e) => { if (WindowState == WindowState.Minimized && page == Page.Scan) Go(Page.Link); };
            SystemEvents.PowerModeChanged += Power;
            SystemEvents.UserPreferenceChanged += Preference;

            Build();
            Go(store.Link == "" ? Page.Link : Page.Home);
            tray.Visible = true;
            if (store.Link != "") engine.Send(new { cmd = "profile", dir = Folder });
        }

        static string Folder => Store.EngineFolder; // the service has its own folder

        /// <summary>Started together with Windows: the service may need a while.</summary>
        public void WaitForWindows() => engine.Patience = TimeSpan.FromSeconds(90);

        // ------------------------------------------------------------------------------------------ the connection

        public void Connect()
        {
            if (phase != Phase.Off) return;
            if (store.Link == "") { Go(Page.Link); return; }
            problem = "";
            wanted = true;
            SetPhase(Phase.Starting);
            engine.Send(new { cmd = "profile", dir = Folder });
        }

        void Start()
        {
            if (testProxy > 0) UseProxy();
            engine.Send(new { cmd = "start", dir = Folder, prefer = Prefer, local = store.LocalSkip });
        }

        string Prefer => store.Prefer != "" ? store.Prefer : account.Text("prefer");

        void Restart()
        {
            if (!wanted) return;
            engine.Tell(new { cmd = "stop" });
            Start();
        }

        public void Disconnect()
        {
            wanted = false;
            engine.Tell(new { cmd = "stop" });
            SetPhase(Phase.Off);
        }

        void Fail(string code)
        {
            Disconnect();
            problem = code;
            Redraw();
        }

        void Toggle()
        {
            if (phase == Phase.Off) Connect(); else Disconnect();
        }

        void Fetch(string link, string tag, bool direct = false) => engine.Send(new { cmd = "fetch", dir = Folder, link, tag, direct });

        /// <summary>Only for tests: the stored settings get a local proxy instead of the VPN interface.</summary>
        void UseProxy()
        {
            string file = Path.Combine(Folder, "profile.json");
            var p = Json.Parse(File.ReadAllText(file, Encoding.UTF8));
            p.Object("config")["inbounds"] = new[] { new Dictionary<string, object> { ["type"] = "mixed", ["tag"] = "in", ["listen"] = "127.0.0.1", ["listen_port"] = testProxy } };
            File.WriteAllText(file, Json.Write(p), new UTF8Encoding(false));
        }

        void Heard(string name, Dictionary<string, object> o)
        {
            bool ok = o.Flag("ok");
            switch (name)
            {
                case "status":
                    if (wanted) Read(o.Object("status"), o.Number("started"));
                    break;
                case "details":
                    changes = o.Object("status").List("events").Reverse().ToList();
                    refresh();
                    break;
                case "stored":
                    if (ok) account = o.Object("profile");
                    if (wanted && phase == Phase.Starting) { if (ok) Start(); else Fetch(store.Link, "start"); }
                    Redraw();
                    break;
                case "started":
                    if (!ok && wanted) Fail("engine");
                    break;
                case "profile":
                    Fetched(ok, o);
                    break;
                case "link":
                    if (ok) { newLink = o.Text("link"); Fetch(newLink, "link"); } else LinkAnswer("bad");
                    break;
                case "scan":
                    scanned(ok ? o.Text("link") : "", o.Text("error") == "bad link" ? "badcode" : "code", o.Text("tag"));
                    break;
                case "reported":
                    reportState = ok ? "sent" : "failed";
                    refresh();
                    break;
                case "update":
                    offer = ok && o.Text("version") != "" ? o : null;
                    if (ok && offer == null) { store.UpdateChecked = Now; store.Save(); } // an offer is not stored: it has to come back after a restart
                    checkState = !ok ? "failed" : "newest";
                    updateState = "";
                    if (checking && offer != null && page == Page.Settings) Go(Page.Home);
                    checking = false;
                    Redraw();
                    break;
                case "progress":
                    updateState = o.Text("percent");
                    Redraw();
                    break;
                case "downloaded":
                    if (ok) InstallUpdate(o.Text("path"));
                    else { updateState = "download"; Redraw(); }
                    break;
                case "exit":
                    Died();
                    break;
                case "unreachable":
                    Unreachable(o.Text("error"));
                    break;
                case "bye": // the app is being updated or removed
                    Leave();
                    break;
            }
        }

        void Read(Dictionary<string, object> s, long since)
        {
            string state = s.Text("state");
            offline = s.Text("net") == "none";
            site = s.Text("site");
            ping = s.Number("ping");
            started = since;
            paths = s.List("paths").Select(p => new PathInfo
            {
                Tag = p.Text("tag"), Site = p.Text("site"), Alive = p.Flag("alive"), Active = p.Flag("active"), Resting = p.Flag("rest"),
                Ping = p.Number("ping"), Real = p.Number("real"),
            }).ToList();
            long d = s.Number("down"), u = s.Number("up");
            double seconds = (DateTime.UtcNow - rateAt).TotalSeconds;
            if (d < down || u < up || seconds > 5) (downRate, upRate, down, up, rateAt) = (0, 0, d, u, DateTime.UtcNow);
            else if (seconds > .4)
            {
                downRate = downRate * .4 + (d - down) / seconds * .6;
                upRate = upRate * .4 + (u - up) / seconds * .6;
                (down, up, rateAt) = (d, u, DateTime.UtcNow);
            }
            SetPhase(state == "on" ? Phase.On : state == "searching" ? Phase.Searching : Phase.Starting);
        }

        /// <summary>The panel does not know the link or has switched the subscription off.</summary>
        bool Refused => problem == "link" || problem == "disabled";

        void Fetched(bool ok, Dictionary<string, object> o)
        {
            string error = o.Text("error"), tag = o.Text("tag");
            if (ok)
            {
                account = o.Object("profile");
                if (Refused) problem = "";
                if (store.Prefer == "") engine.Tell(new { cmd = "prefer", prefer = Prefer });
            }
            if (tag == "link") LinkAnswer(ok ? "" : error);
            else if (tag == "start")
            {
                if (wanted && phase == Phase.Starting) { if (ok) Start(); else Fail(error); }
            }
            else if (ok && o.Flag("changed") && phase != Phase.On) Restart(); // the servers have moved
            else if (!ok && (error == "link" || error == "disabled")) problem = error;
            Redraw();
        }

        /// <summary>There is no engine: whatever is waiting for an answer gets this one.</summary>
        void Unreachable(string error)
        {
            if (linkBusy) LinkAnswer(error);
            scanned("", error, "camera");
            if (reportState == "sending") reportState = "failed";
            if (checking) (checking, checkState) = (false, "failed");
            if (updateState != "") updateState = "download";
            if (wanted) Fail(error); else Redraw();
        }

        /// <summary>The engine ended by itself. The connection must come back without anybody noticing.</summary>
        void Died()
        {
            if (!wanted) return;
            crashes.RemoveAll(t => (DateTime.UtcNow - t).TotalMinutes > 5);
            crashes.Add(DateTime.UtcNow);
            if (crashes.Count > 5) { Fail("engine"); return; }
            SetPhase(Phase.Starting);
            var wait = new DispatcherTimer { Interval = TimeSpan.FromSeconds(1) };
            wait.Tick += (s, e) => { wait.Stop(); if (wanted) Start(); };
            wait.Start();
        }

        void SetPhase(Phase next)
        {
            if (next != phase)
            {
                bool looking = next == Phase.Starting || next == Phase.Searching;
                if (looking && (phase == Phase.Off || phase == Phase.On)) searchingSince = DateTime.UtcNow;
                if (next == Phase.On && Refused) problem = ""; // it lets us in again
                if (next == Phase.Off) { (offline, downRate, upRate, down, up) = (false, 0, 0, 0, 0); paths.Clear(); changes.Clear(); water.Clear(); }
                phase = next;
                look.Set(phase);
                Tray();
            }
            Redraw();
        }

        void EverySecond()
        {
            var now = DateTime.UtcNow;
            if (phase == Phase.On) water.Push(downRate);
            if (page == Page.Paths && IsVisible && phase != Phase.Off) engine.Tell(new { cmd = "details" });
            if (IsVisible) Redraw();
            // A new version: asked soon after the window opens, connected or not. Without an answer again after five minutes.
            if (store.Link != "" && (phase == Phase.On || IsVisible) && !checking && updateState == "" && offer == null
                && Now - store.UpdateChecked > (IsVisible ? 6 * 3600 : 86400) && (now - looked).TotalSeconds > 300)
            {
                looked = now;
                engine.Send(new { cmd = "check", dir = Folder });
            }
            if (store.Link == "" || (now - asked).TotalSeconds < 60) return;
            // Keeps the profile fresh. While no path works the servers may have moved: ask the panel around the VPN.
            bool lost = wanted && phase != Phase.On && !offline && (now - searchingSince).TotalSeconds > 8;
            bool old = (phase == Phase.On || IsVisible) && Now - account.Number("fetched") > (IsVisible ? 1800 : 6 * 3600);
            if (lost || old) { asked = now; Fetch(store.Link, "care", lost); }
        }

        static long Now => DateTimeOffset.UtcNow.ToUnixTimeSeconds();

        void Power(object sender, PowerModeChangedEventArgs e)
        {
            if (e.Mode == PowerModes.Resume) Dispatcher.BeginInvoke(new Action(() => { if (wanted) engine.Tell(new { cmd = "recheck" }); }));
        }

        void Preference(object sender, UserPreferenceChangedEventArgs e) => Dispatcher.BeginInvoke(new Action(() => look.Set(phase)));

        // ------------------------------------------------------------------------------------------ updates

        void Update()
        {
            updateState = "0";
            Redraw();
            engine.Send(new { cmd = "download", dir = Folder });
        }

        /// <summary>Windows installs the file, after the user has agreed. It ends this program and starts the new one.</summary>
        void InstallUpdate(string file)
        {
            updateState = "installing";
            Redraw();
            if (testProxy > 0) return;
            try
            {
                var p = new Process { EnableRaisingEvents = true };
                p.StartInfo = new ProcessStartInfo(Path.Combine(Environment.SystemDirectory, "msiexec.exe"), "/i \"" + file + "\" /passive" + (wanted ? " OPEN=--connect" : "")) { UseShellExecute = false };
                p.Exited += (s, e) => Dispatcher.BeginInvoke(new Action(() => { updateState = "install"; Redraw(); })); // still here: it was refused
                p.Start();
            }
            catch (Exception) { updateState = "install"; Redraw(); }
        }

        // ------------------------------------------------------------------------------------------ window and tray

        public void Appear()
        {
            Show();
            if (WindowState == WindowState.Minimized) WindowState = WindowState.Normal;
            if (ShowActivated) Activate();
            Redraw();
        }

        public void Leave()
        {
            wanted = false;
            tray.Visible = false;
            tray.Dispose();
            engine.Quit();
            Application.Current.Shutdown();
        }

        protected override void OnClosing(CancelEventArgs e)
        {
            e.Cancel = true;
            if (phase == Phase.Off) { Leave(); return; }
            if (page == Page.Scan) Go(Page.Link);
            Hide();
            if (store.TrayHintShown) return;
            store.TrayHintShown = true;
            store.Save();
            tray.ShowBalloonTip(5000, "Maple VPN", w.TrayHint, Forms.ToolTipIcon.None);
        }

        protected override void OnSourceInitialized(EventArgs e)
        {
            base.OnSourceInitialized(e);
            var handle = new WindowInteropHelper(this).Handle;
            int round = 2, none = unchecked((int)0xFFFFFFFE);
            DwmSetWindowAttribute(handle, 33, ref round, 4); // round corners and no grey line around the colour, on Windows 11
            DwmSetWindowAttribute(handle, 34, ref none, 4);
        }

        [DllImport("dwmapi.dll")]
        static extern int DwmSetWindowAttribute(IntPtr window, int attribute, ref int value, int size);

        void Tray()
        {
            string name = phase == Phase.Off ? "tray-off.ico" : phase == Phase.On ? "tray-on.ico" : "tray-wait.ico";
            var old = tray.Icon;
            using (var s = typeof(MainWindow).Assembly.GetManifestResourceStream(name)) tray.Icon = new System.Drawing.Icon(s, Forms.SystemInformation.SmallIconSize);
            old?.Dispose();
            tray.Text = "Maple VPN\n" + StateText;
            var menu = new Forms.ContextMenuStrip { RightToLeft = w.Rtl ? Forms.RightToLeft.Yes : Forms.RightToLeft.No, ShowImageMargin = false };
            menu.Items.Add(w.OpenWindow, null, (s, e) => Appear());
            menu.Items.Add(phase == Phase.Off ? w.Connect : w.Disconnect, null, (s, e) => Toggle());
            menu.Items.Add(new Forms.ToolStripSeparator());
            menu.Items.Add(w.Quit, null, (s, e) => Leave());
            tray.ContextMenuStrip = menu;
        }

        string StateText => phase == Phase.Off ? w.Off : phase == Phase.On ? w.On : offline ? w.Offline : phase == Phase.Starting ? w.Starting : w.Searching;

        // ------------------------------------------------------------------------------------------ the screen

        /// <summary>Everything that stays while the pages change. Runs again when the language changes.</summary>
        void Build()
        {
            Tray();
            root.Children.Clear();
            root.RowDefinitions.Clear();
            root.RowDefinitions.Add(new RowDefinition { Height = new GridLength(46) });
            root.RowDefinitions.Add(new RowDefinition());

            Grid.SetRowSpan(water, 2);
            root.Children.Add(water);

            // the bar on top stays where Windows has it, in both languages
            var bar = new DockPanel { FlowDirection = FlowDirection.LeftToRight };
            foreach (var (icon, text, click) in new (string, string, Action)[] { ("close", w.CloseWindow, Close), ("minimize", w.Minimize, () => WindowState = WindowState.Minimized) })
            {
                var b = Ui.Button(this, null, click, "CaptionButton", icon);
                AutomationProperties.SetName(b, text);
                WindowChrome.SetIsHitTestVisibleInChrome(b, true);
                DockPanel.SetDock(b, Dock.Right);
                bar.Children.Add(b);
            }
            bar.Children.Add(new TextBlock { Text = "Maple VPN", FontSize = 15, FontWeight = FontWeights.Bold, VerticalAlignment = VerticalAlignment.Center, Margin = new Thickness(24, 0, 0, 0) });
            root.Children.Add(bar);

            var body = new Grid { FlowDirection = w.Rtl ? FlowDirection.RightToLeft : FlowDirection.LeftToRight };
            body.ColumnDefinitions.Add(new ColumnDefinition { Width = new GridLength(400) });
            body.ColumnDefinitions.Add(new ColumnDefinition());
            Grid.SetRow(body, 1);
            root.Children.Add(body);

            if (leafButton != null) leafButton.Content = null;
            var leafPlace = new Border();
            leafButton = new Button { Style = (Style)FindResource("LeafButton"), Content = leaf, Width = 340, Height = 340, VerticalAlignment = VerticalAlignment.Top, Margin = new Thickness(30, 14, 10, 0), RenderTransformOrigin = new Point(.5, .5), RenderTransform = new ScaleTransform() };
            leafPlace.RenderTransform = water.Lift;
            leafButton.Click += (s, e) => { if (store.Link != "") { if (page != Page.Home) Go(Page.Home); Toggle(); } };
            leafButton.PreviewMouseDown += (s, e) => Press(.965);
            leafButton.PreviewMouseUp += (s, e) => Press(1);
            leafButton.MouseLeave += (s, e) => Press(1);
            leafPlace.Child = leafButton;
            body.Children.Add(leafPlace);

            pane = new ContentControl { Focusable = false };
            Grid.SetColumn(pane, 1);
            body.Children.Add(pane);

            var row = new Grid { VerticalAlignment = VerticalAlignment.Bottom, Margin = new Thickness(48, 0, 48, 18) };
            figures = new TextBlock[3];
            var labels = new[] { w.Download, w.Upload, w.Duration };
            for (int i = 0; i < 3; i++)
            {
                row.ColumnDefinitions.Add(new ColumnDefinition());
                var s = new StackPanel();
                s.Children.Add(Ui.Say(labels[i], 12.5, "", "Soft"));
                s.Children.Add(figures[i] = Ui.Say("", 18, "bold"));
                Grid.SetColumn(s, i);
                row.Children.Add(s);
            }
            Grid.SetColumnSpan(row, 2);
            figureRow = row;
            body.Children.Add(row);
        }

        void Press(double scale)
        {
            var s = (ScaleTransform)leafButton.RenderTransform;
            var a = new DoubleAnimation(scale, TimeSpan.FromMilliseconds(scale < 1 ? 90 : 260)) { EasingFunction = scale < 1 ? null : new BackEase { EasingMode = EasingMode.EaseOut, Amplitude = .6 } };
            s.BeginAnimation(ScaleTransform.ScaleXProperty, a);
            s.BeginAnimation(ScaleTransform.ScaleYProperty, a);
        }

        void Go(Page next)
        {
            current?.Stop();
            current = null;
            page = next;
            refresh = () => { };
            scanned = (link, error, tag) => { };
            FrameworkElement content;
            switch (next)
            {
                case Page.Link: content = LinkPage(); break;
                case Page.Scan: content = ScanPage(); break;
                case Page.Paths: content = PathsPage(); break;
                case Page.Settings: content = SettingsPage(); break;
                case Page.Report: content = ReportPage(); break;
                default: content = HomePage(); break;
            }
            pane.Content = content;
            if (Look.Motion && IsVisible)
            {
                var slide = new TranslateTransform();
                content.RenderTransform = slide;
                var ease = new CubicEase { EasingMode = EasingMode.EaseOut };
                content.BeginAnimation(OpacityProperty, new DoubleAnimation(0, 1, TimeSpan.FromMilliseconds(200)));
                slide.BeginAnimation(TranslateTransform.XProperty, new DoubleAnimation(next == Page.Home ? -14 : 14, 0, TimeSpan.FromMilliseconds(260)) { EasingFunction = ease });
            }
            Redraw();
        }

        /// <summary>Brings what is on the screen up to date.</summary>
        void Redraw()
        {
            if (figures == null) return;
            var families = Families();
            leaf.Show(phase, families.FindIndex(f => f.Any(p => p.Active)), families.Select(f => f.All(p => !p.Alive)).ToArray(), downRate + upRate > 1500);
            AutomationProperties.SetName(leafButton, (phase == Phase.Off ? w.Connect : w.Disconnect) + ". " + StateText);
            bool home = page == Page.Home && phase == Phase.On;
            water.Rise(home ? 1 : 0);
            figureRow.Visibility = home ? Visibility.Visible : Visibility.Hidden;
            figures[0].Text = w.Speed((long)downRate);
            figures[1].Text = w.Speed((long)upRate);
            figures[2].Text = w.Time(Now - started);
            refresh();
        }

        List<List<PathInfo>> Families() => paths.GroupBy(p => p.Family).Select(g => g.ToList()).ToList();

        string SiteName(string key)
        {
            var names = account.Object("sites").Object(key);
            string name = names.Text(store.Language);
            return name != "" ? name : names.Text("en") != "" ? names.Text("en") : key;
        }

        /// <summary>"Canada 2": the site, with a number when it has several paths.</summary>
        string PathName(string tag)
        {
            string family = tag.Split('~')[0], key = paths.FirstOrDefault(p => p.Tag == tag || p.Family == family)?.Site ?? "";
            var same = paths.Where(p => p.Site == key).Select(p => p.Family).Distinct().ToList();
            return SiteName(key) + (same.Count > 1 ? " " + w.Number(same.IndexOf(family) + 1) : "");
        }

        // ------------------------------------------------------------------------------------------ pages

        FrameworkElement HomePage()
        {
            var state = Ui.Say("", 42, "black");
            state.LineHeight = 56;
            var hint = Ui.Say("", 16, "", "Soft").At(0, 4, 0, 0);
            var strip = new Border { CornerRadius = new CornerRadius(17, 17, 17, 5), Padding = new Thickness(18, 12, 10, 10), Margin = new Thickness(0, 0, 0, 22) };
            strip.SetResourceReference(Border.BackgroundProperty, "Plate");
            var label = Ui.Say("", 16.5, "bold", "");
            var power = Ui.Icon("power", 21);
            var inside = new StackPanel { Orientation = Orientation.Horizontal };
            inside.Children.Add(power);
            inside.Children.Add(label.At(10));
            var connect = Ui.Button(this, null, Toggle, "InkButton").At(0, 20, 0, 0);
            connect.Content = inside;
            connect.MinHeight = 56;
            var buttons = new WrapPanel { Margin = new Thickness(0, 12, 0, 0) };
            buttons.Children.Add(Ui.Button(this, w.Paths, () => Go(Page.Paths), icon: "paths").At(0, 0, 10));
            buttons.Children.Add(Ui.Button(this, w.Report, () => Go(Page.Report), icon: "report").At(0, 0, 10));
            var settings = Ui.Button(this, null, () => Go(Page.Settings), icon: "settings");
            settings.ToolTip = w.Settings;
            AutomationProperties.SetName(settings, w.Settings);
            settings.Padding = new Thickness(14, 0, 14, 0);
            buttons.Children.Add(settings);

            var column = new StackPanel { VerticalAlignment = VerticalAlignment.Center, Margin = new Thickness(30, 0, 44, 128) };
            foreach (var e in new FrameworkElement[] { strip, state, hint, connect, buttons }) column.Children.Add(e);
            var place = new Border { Child = column, RenderTransform = water.Lift };

            string shownStrip = null;
            refresh = () =>
            {
                bool looking = phase == Phase.Starting || phase == Phase.Searching;
                bool stuck = looking && !offline && (DateTime.UtcNow - searchingSince).TotalSeconds > 30;
                state.Text = stuck ? w.Stuck : StateText;
                label.Text = phase == Phase.Off ? w.Connect : phase == Phase.On ? w.Disconnect : w.Cancel;
                AutomationProperties.SetName(connect, label.Text);
                connect.Style = (Style)FindResource(phase == Phase.Off ? "InkButton" : "PlateButton"); // it only calls for a click when there is something to do
                hint.Text = phase == Phase.Off ? problem == "" ? w.OffHint : w.Problem(problem)
                    : phase == Phase.On ? w.Through(SiteName(site)) + (ping > 0 ? " · " + w.Ping(ping) : "")
                    : offline ? w.OfflineHint : Refused ? w.Problem(problem) : stuck ? w.StuckHint : phase == Phase.Starting ? w.StartingHint : w.SearchingHint;
                var (text, action, click) = Strip();
                strip.Visibility = text == null ? Visibility.Collapsed : Visibility.Visible;
                if (text == shownStrip) return;
                shownStrip = text;
                var s = new StackPanel();
                if (text != null) s.Children.Add(Ui.Say(text, 14.5));
                if (action != null)
                {
                    var b = Ui.Button(this, action, click, "LinkButton");
                    b.HorizontalAlignment = HorizontalAlignment.Right;
                    s.Children.Add(b);
                }
                strip.Child = s;
            };
            return new Border { Child = place }; // the outer one is moved when pages change
        }

        /// <summary>The one thing the user should know now, the most important first.</summary>
        (string text, string action, Action click) Strip()
        {
            string Local(Dictionary<string, object> texts) => texts.Text(store.Language) != "" ? texts.Text(store.Language) : texts.Text("en");
            if (updateState == "installing") return (w.Installing, null, null);
            if (updateState == "download" || updateState == "install") return (w.Problem(updateState), w.UpdateNow, Update);
            if (updateState != "") return (w.Updating(w.Digits(updateState)), null, null);
            if (offer != null)
            {
                string notes = Local(offer.Object("notes"));
                return (w.UpdateReady(w.Release(offer.Text("version"))) + (notes == "" ? "" : "\n" + notes), w.UpdateNow, Update);
            }
            string notice = Local(account.Object("notice"));
            if (notice != "" && notice != store.SeenNotice) return (notice, w.GotIt, () => { store.SeenNotice = notice; store.Save(); Redraw(); });
            long quota = account.Number("quota"), used = account.Number("used"), expire = account.Number("expire");
            if (quota > 0 && quota - used < quota / 10) return (w.NearlyUsed(w.Size(Math.Max(0, quota - used))), null, null);
            if (expire > 0 && expire - Now < 5 * 86400) return (w.EndsSoon(w.Date(expire)), null, null);
            return (null, null, null);
        }

        /// <summary>A page with a title and a way back, which scrolls when it is long.</summary>
        FrameworkElement Frame(string title, bool back, params UIElement[] content)
        {
            var top = new StackPanel { Orientation = Orientation.Horizontal, Margin = new Thickness(18, 0, 44, 8), MinHeight = 46 };
            if (back)
            {
                var b = Ui.Button(this, null, () => Go(page == Page.Scan ? Page.Link : page == Page.Link ? Page.Settings : Page.Home), "LinkButton", "back");
                b.VerticalAlignment = VerticalAlignment.Center;
                AutomationProperties.SetName(b, w.Back);
                top.Children.Add(b);
            }
            else top.Margin = new Thickness(30, 0, 44, 8);
            var name = Ui.Say(title, 25, "black");
            name.VerticalAlignment = VerticalAlignment.Center;
            top.Children.Add(name);
            var list = new StackPanel { Margin = new Thickness(30, 0, 44, 24) };
            foreach (var e in content) list.Children.Add(e);
            var page_ = new DockPanel();
            DockPanel.SetDock(top, Dock.Top);
            page_.Children.Add(top);
            page_.Children.Add(new ScrollViewer { Style = (Style)FindResource("Page"), Content = list });
            return page_;
        }

        FrameworkElement PathsPage()
        {
            var rows = new StackPanel();
            var again = Ui.Button(this, w.TestAgain, () => engine.Tell(new { cmd = "recheck" })).At(0, 12, 0, 0);
            var history = new StackPanel();
            engine.Tell(new { cmd = "details" });
            refresh = () =>
            {
                rows.Children.Clear();
                history.Children.Clear();
                again.Visibility = paths.Count == 0 ? Visibility.Collapsed : Visibility.Visible;
                if (paths.Count == 0) rows.Children.Add(Ui.Say(w.OffHint, 15, "medium"));
                foreach (var family in Families())
                {
                    var best = family.FirstOrDefault(p => p.Active) ?? family.FirstOrDefault(p => p.Alive) ?? family[0];
                    var row = new Grid { MinHeight = 54 };
                    foreach (var width in new[] { new GridLength(24), new GridLength(1, GridUnitType.Star), GridLength.Auto }) row.ColumnDefinitions.Add(new ColumnDefinition { Width = width });
                    var dot = new Ellipse { Width = 10, Height = 10, HorizontalAlignment = HorizontalAlignment.Left, VerticalAlignment = VerticalAlignment.Center };
                    dot.SetResourceReference(best.Alive ? Shape.FillProperty : Shape.StrokeProperty, best.Active ? "Live" : "Soft");
                    var name = Ui.Lines(PathName(best.Tag), null);
                    var technical = Ui.Say(best.Family, 12.5, "", "Soft");
                    (technical.FlowDirection, technical.HorizontalAlignment) = (FlowDirection.LeftToRight, HorizontalAlignment.Left);
                    name.Children.Add(technical);
                    string text = best.Active ? w.InUse : !best.Alive ? phase == Phase.On ? w.Blocked : w.Untested : best.Resting ? w.Slow : w.Ping(best.Ping);
                    var state = new StackPanel { VerticalAlignment = VerticalAlignment.Center };
                    state.Children.Add(Ui.Say(text, 15, "medium", best.Active ? "Text" : "Soft"));
                    if (best.Active && best.Real >= 100) state.Children.Add(Ui.Say(w.Fastest(w.Speed(best.Real * 1000)), 12.5, "", "Soft"));
                    foreach (TextBlock t in state.Children) t.TextAlignment = TextAlignment.Right;
                    int column = 0;
                    foreach (var e in new UIElement[] { dot, name, state }) { Grid.SetColumn(e, column++); row.Children.Add(e); }
                    rows.Children.Add(row);
                }
                var known = changes.Where(c => c.Text("k") == "switch" || c.Text("k") == "down").Take(12).ToList();
                if (known.Count > 0) history.Children.Add(Ui.Say(w.Changes, 17, "bold").At(0, 24, 0, 4));
                foreach (var c in known)
                {
                    var line = new DockPanel { Margin = new Thickness(0, 4, 0, 4) };
                    line.Children.Add(Ui.Say(w.Clock(c.Number("t")), 14.5, "", "Soft").At(0, 0, 14));
                    line.Children.Add(Ui.Say(w.Change(c.Text("k"), c.Text("why"), PathName(c.Text("from")), PathName(c.Text("to"))), 14.5));
                    history.Children.Add(line);
                }
            };
            return Frame(w.Paths, true, Ui.Say(w.PathsHint, 14.5, "", "Soft").At(0, 0, 0, 8), rows, again, history);
        }

        string reportState = "";

        FrameworkElement ReportPage()
        {
            reportState = "";
            var note = new TextBox { Style = (Style)FindResource("Field"), Tag = w.ReportNote, MaxLength = 500 };
            AutomationProperties.SetName(note, w.ReportTitle);
            var label = Ui.Say("", 15, "medium", "");
            Button send = null;
            send = Ui.Button(this, null, () =>
            {
                reportState = "sending";
                Redraw();
                engine.Send(new { cmd = "report", dir = Folder, link = store.Link, device = "Windows PC", note = note.Text });
            }, "InkButton");
            send.Content = label;
            bool foreign = account.Flag("foreign"); // nobody to send it to
            var failed = Ui.Say(foreign ? w.ForeignReport : w.NotSent, 14.5).At(0, 12, 0, 0);
            refresh = () =>
            {
                label.Text = reportState == "sending" ? w.Sending : reportState == "sent" ? w.Sent : w.Send;
                AutomationProperties.SetName(send, label.Text);
                send.IsEnabled = !foreign && reportState != "sending" && reportState != "sent";
                failed.Visibility = foreign || reportState == "failed" ? Visibility.Visible : Visibility.Collapsed;
            };
            note.Loaded += (s, e) => note.Focus();
            return Frame(w.ReportTitle, true, note, Ui.Say(w.ReportHint, 12.5, "", "Soft").At(0, 10, 0, 14), send, failed);
        }

        string newLink = "", linkProblem = "", scannedLink = "";
        bool linkBusy;
        Action<string, string, string> scanned = (link, error, tag) => { }; // what the engine has found in a picture

        FrameworkElement LinkPage()
        {
            linkProblem = "";
            linkBusy = false;
            var field = new TextBox { Style = (Style)FindResource("Field"), Tag = "https://", FlowDirection = FlowDirection.LeftToRight };
            AutomationProperties.SetName(field, w.Welcome);
            void Check()
            {
                if (linkBusy || field.Text.Trim() == "") return;
                linkBusy = true;
                linkProblem = "";
                Redraw();
                engine.Send(new { cmd = "link", link = field.Text });
            }
            void Read(BitmapSource picture)
            {
                if (picture == null) { LinkAnswer("code"); return; }
                linkBusy = true;
                linkProblem = "";
                Redraw();
                SendPicture(Pictures.Grey(picture, out int width, out int height), width, height, "picture");
            }
            scanned = (link, error, tag) =>
            {
                if (tag != "picture") return;
                LinkAnswer(link == "" ? error : null);
                if (link == "") return;
                field.Text = link;
                Check();
            };
            var paste = Ui.Button(this, w.Paste, () =>
            {
                try
                {
                    string text = Clipboard.GetText().Trim();
                    var picture = text == "" ? Pictures.Copied() : null;
                    if (picture != null) { Read(picture); return; }
                    field.Text = text;
                }
                catch (ExternalException) { return; } // another program holds the clipboard
                Check();
            }, icon: "paste");
            var label = Ui.Say("", 15, "medium", "");
            var next = Ui.Button(this, null, Check, "InkButton");
            next.Content = label;
            field.KeyDown += (s, e) => { if (e.Key == Key.Enter) Check(); };
            var problemText = Ui.Say("", 14.5, "medium").At(0, 10, 0, 0);
            var buttons = Ui.Pair(paste, next, 1.3).At(0, 16, 0, 0);
            var scan = Ui.Button(this, w.Scan, () => Go(Page.Scan), icon: "scan");
            var open = Ui.Button(this, w.Picture, () =>
            {
                var choose = new OpenFileDialog { Title = w.Picture, Filter = w.Picture + Pictures.Filter };
                if (choose.ShowDialog(this) == true) Read(Pictures.Open(choose.FileName));
            }, icon: "picture");
            var codes = Ui.Pair(scan, open, 1).At(0, 12, 0, 0);
            refresh = () =>
            {
                label.Text = linkBusy ? w.Checking : w.Next;
                AutomationProperties.SetName(next, label.Text);
                next.IsEnabled = !linkBusy && field.Text.Trim() != "";
                paste.IsEnabled = codes.IsEnabled = !linkBusy;
                problemText.Text = linkProblem == "" ? "" : w.Problem(linkProblem);
                problemText.Visibility = linkProblem == "" ? Visibility.Collapsed : Visibility.Visible;
            };
            field.TextChanged += (s, e) => refresh();
            if (scannedLink != "") // the camera has just seen it
            {
                field.Text = scannedLink;
                scannedLink = "";
                Dispatcher.BeginInvoke(new Action(Check));
            }
            var content = new List<UIElement> { Ui.Say(w.WelcomeHint, 14.5, "", "Soft").At(0, 0, 0, 14), field, problemText, buttons, codes };
            bool first = store.Link == "";
            if (first) content.Add(LanguageChoice().At(0, 30, 0, 0));
            return Frame(first ? w.Welcome : w.ChangeLink, !first, content.ToArray());
        }

        void SendPicture(byte[] grey, int width, int height, string tag) => engine.Send(new { cmd = "scan", tag, width, height, pixels = Convert.ToBase64String(grey) });

        /// <summary>The webcam looks for the QR code of a link. What it sees is shown in the colours of the app.</summary>
        FrameworkElement ScanPage()
        {
            var shades = new BitmapPalette(Enumerable.Range(0, 256).Select(i => Color.FromRgb((byte)(23 + i * 210 / 255), (byte)(33 + i * 204 / 255), (byte)(36 + i * 202 / 255))).ToList());
            WriteableBitmap picture = null;
            var glass = new ImageBrush { Stretch = Stretch.UniformToFill, RelativeTransform = new ScaleTransform(w.Rtl ? 1 : -1, 1, .5, .5) }; // like a mirror, which is easier to aim; Persian pages are mirrored already
            var corners = Ui.Icon("corners", 190);
            TextElement.SetForeground(corners, new SolidColorBrush(Color.FromRgb(255, 217, 138)));
            var finder = new Border { Height = 330, CornerRadius = new CornerRadius(28, 28, 28, 8), Background = new SolidColorBrush(Color.FromRgb(23, 33, 36)) };
            finder.Child = new Border { CornerRadius = finder.CornerRadius, Background = glass, Child = corners };
            var text = Ui.Say(w.ScanText, 14.5, "", "Soft").At(0, 0, 0, 14);
            bool asked = false; // the engine looks at one picture at a time
            Camera camera = null;
            camera = new Camera(testFilm, (grey, width, height) => Dispatcher.BeginInvoke(new Action(() =>
            {
                if (camera != current) return;
                if (picture == null || picture.PixelWidth != width || picture.PixelHeight != height)
                    glass.ImageSource = picture = new WriteableBitmap(width, height, 96, 96, PixelFormats.Indexed8, shades);
                picture.WritePixels(new Int32Rect(0, 0, width, height), grey, width, 0);
                if (asked) return;
                asked = true;
                SendPicture(grey, width, height, "camera");
            })), error => Dispatcher.BeginInvoke(new Action(() =>
            {
                if (camera != current) return;
                finder.Visibility = Visibility.Collapsed;
                text.Text = w.Problem(error);
                text.SetResourceReference(TextBlock.ForegroundProperty, "Text");
            })));
            current = camera;
            scanned = (link, error, tag) =>
            {
                if (tag != "camera" || camera != current) return;
                asked = false;
                if (link != "") { scannedLink = link; Go(Page.Link); }
                else if (error != "code") text.Text = w.Problem(error);
            };
            return Frame(w.Scan, true, text, finder);
        }

        Camera current;
        readonly string testFilm = Environment.GetEnvironmentVariable("MAPLE_TEST_FILM"); // instead of the webcam

        void LinkAnswer(string error)
        {
            linkBusy = false;
            linkProblem = error ?? "";
            if (error == "")
            {
                store.Link = newLink;
                store.Save();
                problem = "";
                Restart();
                if (page == Page.Link) Go(Page.Home);
            }
            Redraw();
        }

        FrameworkElement LanguageChoice() => Ui.Choice(this, new[] { ("fa", "فارسی"), ("en", "English") }, store.Language, language =>
        {
            store.Language = language;
            store.Save();
            w = Words.Of(language);
            // after the click has been dealt with: the button itself is about to disappear
            Dispatcher.BeginInvoke(new Action(() => { Build(); Go(page); }));
        });

        string checkState = "";
        bool checking;

        FrameworkElement SettingsPage()
        {
            checkState = "";
            var list = new List<UIElement> { Ui.Say(w.Language, 15, "medium").At(0, 0, 0, 6), LanguageChoice() };
            var sites = account.Object("sites");
            if (sites != null && sites.Count > 1)
            {
                list.Add(Ui.Lines(w.Exit, w.ExitHint).At(0, 18, 0, 6));
                var options = new[] { ("", w.Automatic) }.Concat(sites.Keys.OrderByDescending(k => k, StringComparer.Ordinal).Select(k => (k, SiteName(k)))).ToArray();
                list.Add(Ui.Choice(this, options, store.Prefer, key =>
                {
                    store.Prefer = key;
                    store.Save();
                    engine.Tell(new { cmd = "prefer", prefer = Prefer });
                }));
            }
            list.Add(Ui.Switch(this, w.LocalSkip, w.LocalSkipHint, store.LocalSkip, on => { store.LocalSkip = on; store.Save(); Restart(); }).At(0, 16, 0, 9));
            list.Add(Ui.Switch(this, w.StartWithWindows, w.StartWithWindowsHint, store.StartWithWindows, on =>
            {
                store.StartWithWindows = on; // Windows always starts the app, which ends at once when this is off
                store.Save();
            }));
            if (account != null)
            {
                long quota = account.Number("quota"), expire = account.Number("expire");
                string mark = w.Rtl ? "\u200F" : ""; // keeps a Latin name and the number after it in order
                string text = mark + account.Text("name") + mark + " · " + w.Usage(w.Size(account.Number("used")), quota > 0 ? w.Size(quota) : null) + "\n" + w.Until(expire > 0 ? w.Date(expire) : null);
                if (account.Flag("foreign")) text = (account.Text("name") != "" ? mark + account.Text("name") + mark + "\n" : "") + w.Foreign;
                list.Add(Ui.Line(this, w.Subscription, Ui.Say(text, 12.5, "", "Soft"), false, null));
            }
            list.Add(Ui.Line(this, w.ChangeLink, null, true, () => Go(Page.Link)));
            var check = Ui.Say("", 12.5, "", "Soft");
            list.Add(Ui.Line(this, w.Version + " " + w.Release(Program.Version), check, false, () =>
            {
                if (checking) return;
                checking = true;
                engine.Send(new { cmd = "check", dir = Folder });
                Redraw();
            }));
            list.Add(Ui.Line(this, w.Source, Ui.Say(w.SourceHint, 12.5, "", "Soft"), false, Program.Source == "" ? (Action)null : () => Process.Start(new ProcessStartInfo("explorer.exe", Program.Source))));
            list.Add(Ui.Say(w.Designed, 12.5, "", "Soft").At(0, 10, 0, 0));
            refresh = () => check.Text = checking ? "…" : checkState == "" ? w.CheckUpdate : checkState == "newest" ? w.UpToDate : w.NoAnswer;
            return Frame(w.Settings, true, list.ToArray());
        }
    }
}
