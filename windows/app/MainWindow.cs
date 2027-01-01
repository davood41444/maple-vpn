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
        public bool Alive, Active, Resting, Tested, Closed, Helps; // Closed: no answer several times in a row, not only last time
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
        Phase face = Phase.Off;     // what the window shows: it is only green while the connection can be used
        bool moving;                // connected, but the path is being changed at this moment
        string kind = "";           // the protocol by its usual name, "home" for a bridge at somebody's home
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
        enum Page { Home, Link, Scan, Paths, Settings, Report, Servers, Telegram }
        Page page, above = Page.Settings; // above: the page from which the servers or Telegram were opened
        readonly Grid root = new Grid();
        readonly Water water;
        readonly Flag flag = new Flag();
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
            UseLayoutRounding = true;
            TextOptions.SetTextFormattingMode(this, TextFormattingMode.Ideal);
            look = new Look(Resources);
            Resources.MergedDictionaries.Add(new ResourceDictionary { Source = new Uri("pack://application:,,,/Theme.xaml") });
            Background = look.Back;
            SetResourceReference(ForegroundProperty, "Text");
            water = new Water(look) { VerticalAlignment = VerticalAlignment.Bottom };
            leaf = new Leaf(look);
            look.Set(face);
            Content = root;

            tray.Text = "Maple VPN";
            tray.MouseClick += (s, e) => { if (e.Button == Forms.MouseButtons.Left) Appear(); };
            tray.BalloonTipClicked += (s, e) => Appear();
            clock.Tick += (s, e) => EverySecond();
            clock.Start();
            KeyDown += (s, e) => { if (e.Key == Key.Escape && page == Page.Scan) Go(Page.Link); else if (e.Key == Key.Escape && page != Page.Home && store.Link != "") Go(Back); };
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
            if (store.Text && !account.Flag("has_text")) { store.Text = false; store.Save(); } // another link, or the panel has taken it away
            StopTest();
            if (testProxy > 0) UseProxy();
            engine.Send(new { cmd = "start", dir = Folder, link = store.Link, prefer = Prefer, local = store.LocalSkip, text = store.Text });
        }

        string Prefer => store.Pin != "" ? store.Pin : store.Prefer != "" ? store.Prefer : account.Text("prefer");

        void Restart()
        {
            if (!wanted) return;
            engine.Tell(new { cmd = "stop" });
            Start();
        }

        public void Disconnect()
        {
            wanted = false;
            if (store.Text) { store.Text = false; store.Save(); }
            engine.Tell(new { cmd = "stop" });
            SetPhase(Phase.Off);
        }

        /// <summary>Switches the emergency mode on or off, and connects.</summary>
        void SetText(bool on)
        {
            store.Text = on;
            store.Save();
            Go(Page.Home);
            if (phase == Phase.Off) { if (on) Connect(); return; }
            searchingSince = DateTime.UtcNow;
            SetPhase(Phase.Starting);
            Restart();
        }

        void Fail(string code)
        {
            Disconnect();
            problem = code;
            Redraw();
        }

        void Toggle()
        {
            if (phase == Phase.Off) { Connect(); return; }
            if (phase != Phase.Starting && store.Pin != "") { store.Pin = ""; store.Save(); } // a path chosen by hand was for this connection; a country stays chosen
            Disconnect();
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
                    if (ok)
                    {
                        account = o.Object("profile");
                        // the engine of older versions did not know whose profile it has
                        if (store.Servers.Count == 0 && store.Link != "") { engine.Send(new { cmd = "open", dir = Folder, link = store.Link, cached = true }); Keep(store.Link); }
                    }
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
                    if (ok) engine.Send(new { cmd = "open", dir = Folder, link = o.Text("link") }); else LinkAnswer("bad");
                    break;
                case "opened":
                    Opened(ok, o);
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
                    if (offer != null) Prepare();
                    if (checking && offer != null && page == Page.Settings) Go(Page.Home);
                    checking = false;
                    Redraw();
                    break;
                case "progress":
                    if (quiet) break;
                    updateState = o.Text("percent");
                    Redraw();
                    break;
                case "downloaded":
                    if (ok) loaded = true;
                    if (quiet) { quiet = false; Redraw(); break; }
                    if (ok) InstallUpdate(o.Text("path"));
                    else { updateState = "download"; Redraw(); }
                    break;
                case "test":
                    Tested(ok, o);
                    break;
                case "exit":
                    testing.Clear();
                    trials.Clear();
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

        static List<PathInfo> PathsOf(Dictionary<string, object> s) => s.List("paths").Select(p => new PathInfo
        {
            Tag = p.Text("tag"), Site = p.Text("site"), Alive = p.Flag("alive"), Active = p.Flag("active"), Resting = p.Flag("rest"),
            Ping = p.Number("ping"), Real = p.Number("real"), Tested = p.Number("seen") > 0, Closed = p.Flag("closed"), Helps = p.Flag("helps"),
        }).ToList();

        // ------------------------------------------------------------------------------------------ tests before connecting

        /// <summary>What was measured of one server while the VPN was off.</summary>
        class Trial
        {
            public List<PathInfo> Paths = new List<PathInfo>();
            public bool Running = true;
            public string Problem = "";
            public DateTime At = DateTime.UtcNow;
            public PathInfo Best => Paths.Where(p => p.Alive).OrderBy(p => p.Ping).FirstOrDefault();
        }

        readonly Dictionary<string, Trial> trials = new Dictionary<string, Trial>(); // by the link of the server
        readonly Queue<string> testing = new Queue<string>(); // the first one is running

        void Test(IEnumerable<string> links, bool speed)
        {
            if (testing.Count > 0) { StopTest(); return; }
            if (phase != Phase.Off) return;
            trials.Clear();
            foreach (string link in links) { testing.Enqueue(link); trials[link] = new Trial(); }
            testSpeed = speed;
            NextTest();
        }

        bool testSpeed;

        static void Rename(Button b, string text)
        {
            var face = ((StackPanel)b.Content).Children.OfType<TextBlock>().First();
            if (face.Text == text) return;
            face.Text = text;
            AutomationProperties.SetName(b, text);
        }

        void NextTest()
        {
            if (testing.Count > 0) engine.Send(new { cmd = "test", dir = Folder, link = testing.Peek(), speed = testSpeed });
            Redraw();
        }

        void StopTest()
        {
            if (testing.Count == 0) return;
            testing.Clear();
            foreach (string link in trials.Where(t => t.Value.Running).Select(t => t.Key).ToList()) trials.Remove(link);
            engine.Tell(new { cmd = "stoptest" });
            Redraw();
        }

        void Tested(bool ok, Dictionary<string, object> o)
        {
            if (testing.Count == 0 || testing.Peek() != o.Text("link") || o.Text("error") == "stopped") return; // it was ended
            var t = trials[testing.Peek()];
            if (ok) t.Paths = PathsOf(o.Object("status")); else (t.Paths, t.Problem) = (new List<PathInfo>(), o.Text("error"));
            if (o.Flag("done"))
            {
                (t.Running, t.At) = (false, DateTime.UtcNow);
                testing.Dequeue();
                NextTest();
            }
            else Redraw();
        }

        /// <summary>What was measured long ago, perhaps in another network, helps nobody. Null while connected.</summary>
        Trial TrialOf(string link) =>
            phase == Phase.Off && trials.TryGetValue(link, out var t) && (t.Running || (DateTime.UtcNow - t.At).TotalMinutes < 10) ? t : null;

        void Read(Dictionary<string, object> s, long since)
        {
            string state = s.Text("state");
            offline = s.Text("net") == "none";
            (site, kind, moving) = (s.Text("site"), s.Text("kind"), s.Flag("moving"));
            ping = s.Number("ping");
            started = since;
            paths = PathsOf(s);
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
            if (o.Text("link") != store.Link) return; // the user has changed to another server meanwhile
            bool renewed = account.Number("fetched") == 0; // the first settings after an update of the app
            if (ok)
            {
                account = o.Object("profile");
                Keep(store.Link);
                if (Refused) problem = "";
                if (store.Pin == "" && store.Prefer == "") engine.Tell(new { cmd = "prefer", prefer = Prefer });
            }
            if (tag == "start")
            {
                if (wanted && phase == Phase.Starting) { if (ok) Start(); else Fail(error); }
            }
            else if (ok && o.Flag("changed") && (phase != Phase.On || renewed)) Restart(); // the servers have moved
            else if (!ok && (error == "link" || error == "disabled")) problem = error;
            Redraw();
        }

        /// <summary>Another server is the one in use now, or it could not be reached.</summary>
        void Opened(bool ok, Dictionary<string, object> o)
        {
            string link = o.Text("link");
            bool other = link != store.Link;
            opening = "";
            if (ok)
            {
                account = o.Object("profile");
                if (other) store.Pin = ""; // the paths of the other one
                store.Link = link;
                Keep(link);
                store.Save();
                if (other || linkBusy) { problem = ""; Restart(); }
                if (other && !linkBusy) Fetch(link, "care"); // what is stored of it may be old
            }
            else if (!linkBusy) serverProblem = o.Text("error");
            if (linkBusy) LinkAnswer(ok ? "" : o.Text("error"));
            if (page == Page.Servers) Go(page);
            Redraw();
        }

        /// <summary>Adds the server in use to the list, or brings its name up to date.</summary>
        void Keep(string link)
        {
            string name = account.Text("name") != "" ? account.Text("name") : account.Text("host");
            var s = store.Servers.Find(x => x.Link == link);
            if (s != null && s.Name == name) return;
            if (s == null) store.Servers.Add(s = new Server { Link = link });
            (s.Name, s.Foreign) = (name, account.Flag("foreign"));
            store.Save();
        }

        /// <summary>There is no engine: whatever is waiting for an answer gets this one.</summary>
        void Unreachable(string error)
        {
            if (linkBusy) LinkAnswer(error);
            if (opening != "") { (opening, serverProblem) = ("", error); if (page == Page.Servers) Go(page); }
            scanned("", error, "camera");
            if (reportState == "sending") reportState = "failed";
            if (checking) (checking, checkState) = (false, "failed");
            quiet = false;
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
            }
            var now = phase == Phase.On && moving ? Phase.Searching : phase;
            if (now != face)
            {
                face = now;
                look.Set(face);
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
            if (offer != null && updateState == "") Remind();
            // A new version: asked soon after the window opens, connected or not. Without an answer again after five minutes.
            if (store.Link != "" && (phase == Phase.On || IsVisible) && !checking && updateState == "" && offer == null
                && Now - store.UpdateChecked > (IsVisible ? 1800 : 3 * 3600) && (now - looked).TotalSeconds > 300)
            {
                looked = now;
                engine.Send(new { cmd = "check", dir = Folder });
            }
            if (store.Text && wanted) return; // on such a day nobody would answer
            if (store.Link == "" || (now - asked).TotalSeconds < 60) return;
            // Keeps the profile fresh. While no path works the servers may have moved: ask the panel around the VPN.
            bool lost = wanted && phase != Phase.On && !offline && (now - searchingSince).TotalSeconds > 8;
            bool old = (phase == Phase.On || IsVisible) && Now - account.Number("fetched") > (IsVisible ? 600 : 6 * 3600);
            if (lost || old) { asked = now; Fetch(store.Link, "care", lost); }
        }

        static long Now => DateTimeOffset.UtcNow.ToUnixTimeSeconds();

        void Power(object sender, PowerModeChangedEventArgs e)
        {
            if (e.Mode == PowerModes.Resume) Dispatcher.BeginInvoke(new Action(() => { if (wanted) engine.Tell(new { cmd = "recheck" }); }));
        }

        void Preference(object sender, UserPreferenceChangedEventArgs e) => Dispatcher.BeginInvoke(new Action(() => look.Set(face)));

        // ------------------------------------------------------------------------------------------ updates

        bool quiet, loaded; // the new version is being fetched in advance; it is here

        /// <summary>Fetches the new version before the user asks for it, so that one click is enough.</summary>
        void Prepare()
        {
            if (!loaded && !quiet)
            {
                quiet = true;
                engine.Send(new { cmd = "download", dir = Folder });
            }
            Remind();
        }

        /// <summary>Again and again until it is installed, but not at night.</summary>
        void Remind()
        {
            string version = offer.Text("version");
            if (IsVisible || store.ToldUpdate == version && (Now - store.ToldUpdateAt < 2 * 3600 || DateTime.Now.Hour < 9 || DateTime.Now.Hour > 21)) return;
            (store.ToldUpdate, store.ToldUpdateAt) = (version, Now);
            store.Save();
            tray.ShowBalloonTip(8000, "Maple VPN", w.UpdateReady(w.Release(version)) + "\n" + w.UpdateImportant, Forms.ToolTipIcon.None);
        }

        void Update()
        {
            updateState = "0";
            Redraw();
            if (quiet) { quiet = false; return; } // it is on its way already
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
            string name = face == Phase.Off ? "tray-off.ico" : face == Phase.On ? "tray-on.ico" : "tray-wait.ico";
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

        Button version;
        TextBlock versionText;
        string versionAnswer = "";
        DateTime versionAsked, versionAnswered;

        void VersionClick()
        {
            if (offer != null && (updateState == "" || updateState == "download" || updateState == "install")) { Go(Page.Home); Update(); return; }
            if (checking || updateState != "") return;
            (checking, versionAsked) = (true, DateTime.UtcNow);
            engine.Send(new { cmd = "check", dir = Folder });
            Redraw();
        }

        void ShowVersion()
        {
            bool ready = offer != null && (updateState == "" || updateState == "download" || updateState == "install");
            if (!checking && versionAsked != default(DateTime)) // the answer stays for a few seconds
            {
                (versionAsked, versionAnswered) = (default(DateTime), DateTime.UtcNow);
                versionAnswer = checkState == "newest" ? w.UpToDate : w.NoAnswer;
            }
            if ((DateTime.UtcNow - versionAnswered).TotalSeconds > 4) versionAnswer = "";
            string text = ready ? w.UpdateNow : checking && versionAsked != default(DateTime) ? "…" : versionAnswer != "" ? versionAnswer : w.Release(Program.Version);
            if (versionText.Text == text) return;
            versionText.Text = text;
            version.Style = (Style)FindResource(ready ? "InkButton" : "LinkButton");
            (version.MinHeight, version.Height, version.Padding) = (28, 28, new Thickness(12, 0, 12, 0));
            version.ToolTip = ready ? w.UpdateReady(w.Release(offer.Text("version"))) : w.CheckUpdate;
            AutomationProperties.SetName(version, ready ? w.UpdateNow : w.Version + " " + w.Release(Program.Version));
        }

        string StateText => phase == Phase.Off ? w.Off : face == Phase.On ? store.Text ? w.TextTitle : w.On : offline ? w.Offline : phase == Phase.Starting ? w.Starting : w.Searching;

        // ------------------------------------------------------------------------------------------ the screen

        /// <summary>Everything that stays while the pages change. Runs again when the language changes.</summary>
        void Build()
        {
            FontFamily = Look.Font(store.Language);
            Tray();
            root.Children.Clear();
            root.RowDefinitions.Clear();
            root.RowDefinitions.Add(new RowDefinition { Height = new GridLength(46) });
            root.RowDefinitions.Add(new RowDefinition());

            Grid.SetRowSpan(flag, 2);
            root.Children.Add(flag);
            Grid.SetRowSpan(water, 2);
            root.Children.Add(water);

            // the bar on top stays where Windows has it, in both languages
            var bar = new DockPanel { FlowDirection = FlowDirection.LeftToRight };
            foreach (var (icon, text, click) in new (string, string, Action)[] { ("close", w.CloseWindow, Close), ("minimize", w.Minimize, () => WindowState = WindowState.Minimized), ("settings", w.Settings, () => { if (store.Link != "" && page != Page.Settings) Go(Page.Settings); }) })
            {
                var b = Ui.Button(this, null, click, "CaptionButton", icon);
                AutomationProperties.SetName(b, text);
                if (icon == "settings") (b.ToolTip, b.Focusable) = (text, true); // the other two are known, and have keys of their own
                WindowChrome.SetIsHitTestVisibleInChrome(b, true);
                DockPanel.SetDock(b, Dock.Right);
                bar.Children.Add(b);
            }
            bar.Children.Add(new TextBlock { Text = "Maple VPN", FontSize = 15, FontWeight = FontWeights.Bold, VerticalAlignment = VerticalAlignment.Center, Margin = new Thickness(24, 0, 0, 0) });
            // the number of this version: a click looks for a new one, and when there is one this is the button that installs it
            version = Ui.Button(this, null, VersionClick, "LinkButton");
            versionText = Ui.Say("", 12.5, "", "");
            version.Content = versionText;
            version.HorizontalAlignment = HorizontalAlignment.Left;
            version.VerticalAlignment = VerticalAlignment.Center;
            version.Margin = new Thickness(8, 0, 0, 0);
            WindowChrome.SetIsHitTestVisibleInChrome(version, true);
            bar.Children.Add(version);
            root.Children.Add(bar);

            var body = new Grid { FlowDirection = w.Rtl ? FlowDirection.RightToLeft : FlowDirection.LeftToRight };
            body.ColumnDefinitions.Add(new ColumnDefinition { Width = new GridLength(400) });
            body.ColumnDefinitions.Add(new ColumnDefinition());
            Grid.SetRow(body, 1);
            root.Children.Add(body);

            if (leafButton != null) leafButton.Content = null;
            var leafPlace = new Border();
            leafButton = new Button { Style = (Style)FindResource("LeafButton"), Content = leaf, Width = 336, Height = 336, VerticalAlignment = VerticalAlignment.Top, Margin = new Thickness(34, 22, 10, 0), RenderTransformOrigin = new Point(.5, .5), RenderTransform = new ScaleTransform() };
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
                case Page.Servers: content = ServersPage(); break;
                case Page.Settings: content = SettingsPage(); break;
                case Page.Telegram: content = TelegramPage(); break;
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
            leaf.Show(face, families.FindIndex(f => f.Any(p => p.Active)), families.Select(f => f.All(p => !p.Alive)).ToArray(), downRate + upRate > 1500);
            AutomationProperties.SetName(leafButton, (phase == Phase.Off ? w.Connect : w.Disconnect) + ". " + StateText);
            bool home = page == Page.Home && phase == Phase.On;
            water.Rise(home ? 1 : 0);
            flag.Show(page == Page.Home && face == Phase.On && !store.Text ? site : "", w.Rtl);
            figureRow.Visibility = home ? Visibility.Visible : Visibility.Hidden;
            figures[0].Text = w.Speed((long)downRate);
            figures[1].Text = w.Speed((long)upRate);
            figures[2].Text = w.Time(Now - started);
            ShowVersion();
            refresh();
        }

        /// <summary>Before connecting only the names of the paths are known.</summary>
        List<PathInfo> Known() => paths.Count > 0 ? paths : TrialOf(store.Link)?.Paths.Count > 0 ? TrialOf(store.Link).Paths : account.List("paths").Select(p => new PathInfo { Tag = p.Text("tag"), Site = p.Text("site") }).ToList();

        List<List<PathInfo>> Families() => Known().GroupBy(p => p.Family).Select(g => g.ToList()).ToList();

        string SiteName(string key)
        {
            var names = account.Object("sites").Object(key);
            string name = names.Text(store.Language);
            return name != "" ? name : names.Text("en") != "" ? names.Text("en") : key;
        }

        /// <summary>"Canada 2": the site, with a number when it has several paths.</summary>
        string PathName(string tag)
        {
            var known = Known();
            string family = tag.Split('~')[0], key = known.FirstOrDefault(p => p.Tag == tag || p.Family == family)?.Site ?? "";
            var same = known.Where(p => p.Site == key).Select(p => p.Family).Distinct().ToList();
            return SiteName(key) + (same.Count > 1 ? " " + w.Number(same.IndexOf(family) + 1) : "");
        }

        // ------------------------------------------------------------------------------------------ pages

        FrameworkElement HomePage()
        {
            var state = Ui.Say("", 42, "black");
            state.LineHeight = 56;
            var way = Ui.Say("", 17, "medium").At(0, 4, 0, 0);
            var hint = Ui.Say("", 16, "", "Soft").At(0, 4, 0, 0);
            var total = Ui.Say("", 13.5, "", "Soft").At(0, 6, 0, 0); // what the panel has counted, on all devices and both servers together
            var strip = new Border { CornerRadius = new CornerRadius(22), Padding = new Thickness(18, 12, 10, 10), Margin = new Thickness(0, 0, 0, 16) };
            strip.SetResourceReference(Border.BackgroundProperty, "Plate");
            var label = Ui.Say("", 16.5, "bold", "");
            var power = Ui.Icon("power", 21);
            var inside = new StackPanel { Orientation = Orientation.Horizontal };
            inside.Children.Add(power);
            inside.Children.Add(label.At(10));
            var connect = Ui.Button(this, null, Toggle, "InkButton").At(0, 20, 0, 0);
            connect.Content = inside;
            connect.MinHeight = 56;
            var doors = new System.Windows.Controls.Primitives.UniformGrid { Rows = 1, Margin = new Thickness(6) };
            var dock = new Border { Child = doors, CornerRadius = new CornerRadius(22) }.At(0, 12, 0, 0);
            dock.SetResourceReference(Border.BackgroundProperty, "Plate");
            string shownDoors = null;

            var column = new StackPanel { VerticalAlignment = VerticalAlignment.Center, Margin = new Thickness(30, 0, 44, 128) };
            foreach (var e in new FrameworkElement[] { strip, state, way, hint, total, connect, dock }) column.Children.Add(e);
            var place = new Border { Child = column, RenderTransform = water.Lift };

            string shownStrip = null;
            refresh = () =>
            {
                bool stuck = Stuck;
                state.Text = stuck ? w.Stuck : StateText;
                label.Text = phase == Phase.Off ? w.Connect : phase == Phase.On ? w.Disconnect : w.Cancel;
                AutomationProperties.SetName(connect, label.Text);
                connect.Style = (Style)FindResource(phase == Phase.Off ? "InkButton" : "PlateButton"); // it only calls for a click when there is something to do
                bool connected = face == Phase.On && !store.Text;
                way.Visibility = connected ? Visibility.Visible : Visibility.Collapsed;
                way.Text = connected ? w.Using(kind, SiteName(site)) : "";
                hint.Text = phase == Phase.Off ? problem == "" ? w.OffHint : w.Problem(problem)
                    : phase == Phase.On && store.Text ? w.TextMode : connected ? string.Join(" · ", new[] { ping > 0 ? w.Ping(ping) : "", paths.Any(p => p.Active && store.Pin == "path:" + p.Family) ? w.ByHand : "" }.Where(x => x != ""))
                    : offline ? w.OfflineHint : phase == Phase.On ? w.MovingHint : Refused ? w.Problem(problem) : store.Text ? stuck ? w.TextStuck : w.TextStarting : stuck ? w.StuckHint : phase == Phase.Starting ? w.StartingHint : w.SearchingHint;
                long used = account.Number("used"), quota = account.Number("quota");
                total.Visibility = used > 0 && !account.Flag("foreign") ? Visibility.Visible : Visibility.Collapsed;
                total.Text = w.Total(w.Size(used), quota > 0 ? w.Size(quota) : null);
                var (text, action, click) = Strip();
                strip.Visibility = text == null ? Visibility.Collapsed : Visibility.Visible;
                (state.FontSize, state.LineHeight) = text == null ? (42, 56) : (33, 46); // a long title has to leave room for the strip
                connect.Margin = new Thickness(0, text == null ? 20 : 12, 0, 0);
                bool messages = store.Text || account.Flag("has_text"), telegram = account.Text("telegram") != "";
                if (messages + " " + telegram != shownDoors)
                {
                    shownDoors = messages + " " + telegram;
                    doors.Children.Clear();
                    doors.Children.Add(Ui.Door(this, w.Paths, "paths", () => Go(Page.Paths)));
                    if (messages) doors.Children.Add(Ui.Door(this, w.TextMode, "message", () => { if (store.Text) SetText(false); else { askText = !askText; Redraw(); } }));
                    if (telegram) doors.Children.Add(Ui.Door(this, w.TelegramOnlyMode, "plane", () => { above = Page.Home; Go(Page.Telegram); }));
                    doors.Children.Add(Ui.Door(this, w.Report, "report", () => Go(Page.Report)));
                }
                if (text + other == shownStrip) return;
                shownStrip = text + other;
                var s = new StackPanel();
                if (text != null) s.Children.Add(new ScrollViewer { Style = (Style)FindResource("Page"), MaxHeight = 88, Content = Ui.Say(text, 14.5).At(0, 0, 14) }); // the news of a version may be long
                if (action != null)
                {
                    var b = Ui.Button(this, action, click, "LinkButton");
                    var links = new StackPanel { Orientation = Orientation.Horizontal, HorizontalAlignment = HorizontalAlignment.Right };
                    if (other != null) links.Children.Add(Ui.Button(this, other, otherClick, "LinkButton"));
                    links.Children.Add(b);
                    s.Children.Add(links);
                }
                strip.Child = s;
            };
            return new Border { Child = place }; // the outer one is moved when pages change
        }

        /// <summary>After half a minute without a path the app says so, instead of promising forever.</summary>
        bool Stuck => (phase == Phase.Starting || phase == Phase.Searching) && !offline && (DateTime.UtcNow - searchingSince).TotalSeconds > 30;

        bool askText; // the user is about to change to the emergency mode
        string other; // a second button of the strip
        Action otherClick;

        /// <summary>The one thing the user should know now, the most important first.</summary>
        (string text, string action, Action click) Strip()
        {
            string Local(Dictionary<string, object> texts) => texts.Text(store.Language) != "" ? texts.Text(store.Language) : texts.Text("en");
            other = null;
            if (askText && !store.Text)
            {
                (other, otherClick) = (w.Cancel, () => { askText = false; Redraw(); });
                return (w.TextOn, w.Connect, () => SetText(true));
            }
            if (updateState == "installing") return (w.Installing, null, null);
            if (updateState == "download" || updateState == "install") return (w.Problem(updateState), w.UpdateNow, Update);
            if (updateState != "") return (w.Updating(w.Digits(updateState)), null, null);
            string telegram = account.Text("telegram");
            Action open = () => { above = Page.Home; Go(Page.Telegram); };
            if (telegram != "" && Stuck && (store.Text || account.Flag("has_text"))) (other, otherClick) = (w.Telegram, open);
            if (store.Text && phase != Phase.Off) return (w.TextOn, w.NormalMode, () => SetText(false));
            if (account.Flag("has_text") && Stuck) return (w.TextNow, w.TextMode, () => SetText(true));
            if (telegram != "" && Stuck) return (w.TelegramNow, w.Telegram, open); // an update would not arrive either
            if (offer != null)
            {
                return (w.UpdateReady(w.Release(offer.Text("version"))) + "\n" + w.UpdateImportant + (loaded ? "\n" + w.UpdateLoaded : ""), w.UpdateNow, Update);
            }
            string notice = Local(account.Object("notice"));
            if (notice != "" && notice != store.SeenNotice) return (notice, w.GotIt, () => { store.SeenNotice = notice; store.Save(); Redraw(); });
            long quota = account.Number("quota"), used = account.Number("used"), expire = account.Number("expire");
            if (quota > 0 && quota - used < quota / 10) return (w.NearlyUsed(w.Size(Math.Max(0, quota - used))), null, null);
            if (expire > 0 && expire - Now < 5 * 86400) return (w.EndsSoon(w.Date(expire)), null, null);
            if (telegram != "" && telegram != store.SeenTelegram) return (w.TelegramReady, w.SetUp, open);
            return (null, null, null);
        }

        Page Back => page == Page.Scan ? Page.Link : page == Page.Link ? Page.Servers : page == Page.Servers || page == Page.Telegram ? above : Page.Home;

        /// <summary>A page with a title and a way back, which scrolls when it is long.</summary>
        FrameworkElement Frame(string title, bool back, params UIElement[] content)
        {
            var top = new StackPanel { Orientation = Orientation.Horizontal, Margin = new Thickness(18, 0, 44, 8), MinHeight = 46 };
            if (back)
            {
                var b = Ui.Button(this, null, () => Go(Back), "LinkButton", "back");
                b.VerticalAlignment = VerticalAlignment.Center;
                AutomationProperties.SetName(b, w.Back);
                top.Children.Add(b);
            }
            else top.Margin = new Thickness(30, 0, 44, 8);
            var name = Ui.Say(title, 25, "black");
            name.VerticalAlignment = VerticalAlignment.Center;
            top.Children.Add(name);
            var list = new StackPanel { Margin = new Thickness(30, 0, 44, 24) };
            foreach (var e in content) if (e != null) list.Children.Add(e);
            var page_ = new DockPanel();
            DockPanel.SetDock(top, Dock.Top);
            page_.Children.Add(top);
            page_.Children.Add(new ScrollViewer { Style = (Style)FindResource("Page"), Content = list });
            return page_;
        }

        DateTime pinned; // when the user has last chosen a path

        void ChoosePath(string family)
        {
            store.Pin = family == "" ? "" : "path:" + family;
            store.Save();
            pinned = DateTime.UtcNow;
            engine.Tell(new { cmd = "prefer", prefer = Prefer });
            Redraw();
        }

        FrameworkElement PathsPage()
        {
            var rows = new StackPanel();
            var again = Ui.Button(this, w.TestAgain, () => engine.Tell(new { cmd = "recheck" }), "SunkButton").At(0, 8, 0, 9);
            var test = Ui.Button(this, w.TestPaths, () => Test(new[] { store.Link }, true)).At(0, 0, 0, 6);
            var cost = Ui.Say(w.TestCost, 12.5, "", "Soft").At(0, 0, 0, 12);
            var failed = Ui.Say("", 14.5, "medium").At(0, 0, 0, 8);
            var away = Ui.Say(w.ChosenAway, 14.5, "medium").At(0, 8, 0, 0);
            var history = new StackPanel();
            var server = store.Servers.Find(x => x.Link == store.Link);
            var top = new StackPanel();
            if (server != null) top.Children.Add(Ui.Line(this, w.Server, Ui.Say(ServerName(server), 12.5, "", "Soft"), true, () => { above = Page.Paths; Go(Page.Servers); }));
            if (store.Text && phase != Phase.Off) return Frame(w.Paths, true, server == null ? null : Ui.Card(top), Ui.Say(w.TextOn, 14.5).At(0, 4, 0, 0)); // there is only this one way
            engine.Tell(new { cmd = "details" });
            string drawn = null;
            RadioButton auto = null;
            var lines = new Dictionary<string, (RadioButton button, TextBlock state, TextBlock speed)>();
            refresh = () =>
            {
                again.Visibility = paths.Count == 0 || phase == Phase.Off ? Visibility.Collapsed : Visibility.Visible;
                var trial = TrialOf(store.Link);
                test.Visibility = phase == Phase.Off ? Visibility.Visible : Visibility.Collapsed;
                cost.Visibility = phase == Phase.Off && !account.Flag("foreign") ? Visibility.Visible : Visibility.Collapsed;
                string offer = testing.Count > 0 ? w.Cancel : trial == null ? w.TestPaths : w.TestAgain;
                Rename(test, offer);
                failed.Text = trial == null || trial.Problem == "" ? "" : w.Problem(trial.Problem);
                failed.Visibility = failed.Text == "" ? Visibility.Collapsed : Visibility.Visible;
                var families = Families();
                // The lines stay while their numbers change: somebody may be about to click one.
                string names = string.Join(" ", families.Select(f => f[0].Family + PathName(f[0].Tag)));
                if (names != drawn)
                {
                    drawn = names;
                    rows.Children.Clear();
                    lines.Clear();
                    if (families.Count == 0) rows.Children.Add(Ui.Say(w.PathsOff, 15, "medium"));
                    else rows.Children.Add(auto = Ui.Pick(this, w.Automatic, Ui.Lines(w.Automatic, w.AutomaticPath), null, () => ChoosePath("")));
                    foreach (var family in families)
                    {
                        string key = family[0].Family;
                        var name = Ui.Lines(PathName(family[0].Tag), null);
                        var technical = Ui.Say(key, 12.5, "", "Soft");
                        (technical.FlowDirection, technical.HorizontalAlignment) = (FlowDirection.LeftToRight, HorizontalAlignment.Left);
                        name.Children.Add(technical);
                        var end = new StackPanel { VerticalAlignment = VerticalAlignment.Center };
                        TextBlock state = Ui.Say("", 15, "medium"), speed = Ui.Say("", 12.5, "", "Soft");
                        foreach (var t in new[] { state, speed }) { t.TextAlignment = TextAlignment.Right; end.Children.Add(t); }
                        var line = Ui.Pick(this, PathName(family[0].Tag) + ", " + key, name, end, () => ChoosePath(key));
                        lines[key] = (line, state, speed);
                        rows.Children.Add(line);
                    }
                }
                string chosen = store.Pin.StartsWith("path:") && lines.ContainsKey(store.Pin.Substring(5)) ? store.Pin.Substring(5) : "";
                if (auto != null) Ui.Mark(auto, chosen == "");
                bool waiting = (DateTime.UtcNow - pinned).TotalSeconds < 7, missing = false;
                foreach (var family in families)
                {
                    var best = family.FirstOrDefault(p => p.Active) ?? family.Where(p => p.Alive).OrderByDescending(p => trial == null ? 0 : p.Real).FirstOrDefault() ?? family[0];
                    var (line, state, speed) = lines[best.Family];
                    bool mine = chosen == best.Family;
                    Ui.Mark(line, mine);
                    if (mine && !best.Active) missing = !waiting;
                    string quiet = family.All(p => p.Closed) ? w.Blocked : w.Silent;
                    bool open = trial != null && (trial.Paths.Count == 0 || !best.Alive && family.Any(p => !p.Tested)); // no answer yet
                    state.Text = open ? trial.Running ? w.Trying : "" : trial != null ? !best.Alive ? quiet : best.Resting ? w.Slow : w.Ping(best.Ping) : phase == Phase.Off ? "" : best.Active ? w.InUse : family.Any(p => p.Helps) ? w.Helping : mine && waiting ? w.Trying : !best.Alive ? phase == Phase.On && family.Any(p => p.Tested) ? quiet : w.Untested : best.Resting ? w.Slow : w.Ping(best.Ping);
                    state.SetResourceReference(TextBlock.ForegroundProperty, best.Active ? "Text" : "Soft");
                    speed.Text = best.Active && best.Real >= 100 || trial != null && best.Alive && best.Real > 0 ? w.Fastest(w.Speed(best.Real * 1000)) : "";
                    speed.Visibility = speed.Text == "" ? Visibility.Collapsed : Visibility.Visible;
                    AutomationProperties.SetHelpText(line, state.Text);
                }
                away.Visibility = missing && phase == Phase.On ? Visibility.Visible : Visibility.Collapsed;
                history.Children.Clear();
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
            return Frame(w.Paths, true, server == null ? null : Ui.Card(top), Ui.Say(w.PathsHint, 14.5, "", "Soft").At(0, 0, 0, 12), failed, test, cost, Ui.Card(rows, away, again), history); // the test above the list, which is longer than the window
        }

        // ------------------------------------------------------------------------------------------ servers

        string opening = "", serverProblem = ""; // opening: the server that is being tried

        /// <summary>The name from its owner; those without one, or with the same one, get a number.</summary>
        string ServerName(Server server)
        {
            string Plain(Server s) => s.Foreign ? s.Name == "" ? w.ForeignServer : s.Name : "Maple" + (s.Name == "" ? "" : " · " + s.Name);
            var same = store.Servers.Where(s => Plain(s) == Plain(server)).ToList();
            return "\u2068" + Plain(server) + "\u2069" + (same.Count > 1 ? " " + w.Number(same.IndexOf(server) + 1) : "");
        }

        FrameworkElement ServersPage()
        {
            string failed = serverProblem;
            serverProblem = "";
            var rows = new StackPanel();
            var states = new Dictionary<string, TextBlock>();
            foreach (var server in store.Servers)
            {
                // the one in use stays, and so does the last subscription of our own: without its link the user could not come back
                bool removable = server.Link != store.Link && (server.Foreign || store.Servers.Count(s => !s.Foreign) > 1);
                Button remove = null;
                if (removable)
                {
                    remove = Ui.Button(this, null, () => { }, "LinkButton", "remove");
                    remove.ToolTip = w.Remove;
                    AutomationProperties.SetName(remove, w.Remove + " " + ServerName(server));
                    bool sure = false;
                    remove.Click += (s, e) => // the second click does it
                    {
                        if (!sure) { sure = true; remove.Content = Ui.Say(w.RemoveSure, 14.5, "medium", ""); AutomationProperties.SetName(remove, w.RemoveSure); return; }
                        store.Servers.Remove(server);
                        store.Save();
                        engine.Tell(new { cmd = "forget", dir = Folder, link = server.Link });
                        Go(Page.Servers);
                    };
                    remove.LostKeyboardFocus += (s, e) => { if (sure) { sure = false; remove.Content = Ui.Icon("remove"); } };
                }
                var pick = Ui.Pick(this, ServerName(server), Ui.Lines(ServerName(server), server.Foreign ? w.ForeignServer : w.OwnServer), states[server.Link] = new TextBlock { VerticalAlignment = VerticalAlignment.Center, Margin = new Thickness(0, 0, 6, 0), FontSize = 15 }, () =>
                {
                    if (opening != "" || server.Link == store.Link) { Go(Page.Servers); return; }
                    opening = server.Link;
                    engine.Send(new { cmd = "open", dir = Folder, link = server.Link, cached = true });
                    Redraw();
                });
                pick.GroupName = "servers";
                Ui.Mark(pick, server.Link == store.Link);
                var row = new DockPanel();
                if (remove != null) { DockPanel.SetDock(remove, Dock.Right); row.Children.Add(remove); }
                row.Children.Add(pick);
                rows.Children.Add(row);
            }
            var content = new List<UIElement> { Ui.Say(w.ServersHint, 14.5, "", "Soft").At(0, 0, 0, 12), Ui.Card(rows) };
            if (failed != "") content.Add(Ui.Say(w.Problem(failed), 14.5, "medium").At(0, 8, 0, 0));
            if (store.Servers.Any(s => s.Foreign)) content.Add(Ui.Say(w.ForeignWarning, 12.5, "", "Soft").At(0, 10, 0, 0));
            var test = Ui.Button(this, w.TestServers, () => Test(store.Servers.Select(s => s.Link), false)).At(0, 6, 0, 0);
            var off = Ui.Say(w.TestOff, 12.5, "", "Soft").At(0, 8, 0, 4);
            content.Add(test);
            content.Add(off);
            refresh = () =>
            {
                test.Visibility = phase == Phase.Off ? Visibility.Visible : Visibility.Collapsed;
                off.Visibility = phase == Phase.Off ? Visibility.Collapsed : Visibility.Visible;
                string offer = testing.Count > 0 ? w.Cancel : w.TestServers;
                Rename(test, offer);
                foreach (var s in states)
                {
                    var trial = TrialOf(s.Key);
                    s.Value.Text = trial == null ? "" : trial.Best != null ? w.Ping(trial.Best.Ping) : trial.Running ? w.Trying : w.Silent;
                }
            };
            content.Add(Ui.Button(this, w.AddServer, () => Go(Page.Link), icon: "add").At(0, 6, 0, 0));
            return Frame(w.Servers, true, content.ToArray());
        }

        /// <summary>Hands Telegram a proxy of its own. The link comes from the panel, not everybody has one.</summary>
        FrameworkElement TelegramPage()
        {
            string link = account.Text("telegram"); // the engine has checked it
            store.SeenTelegram = link;
            store.Save();
            var steps = new StackPanel();
            int n = 0;
            foreach (string step in new[] { w.TelegramStep1, w.TelegramStep2, w.TelegramStep3 })
            {
                var line = new DockPanel { Margin = new Thickness(0, 4, 0, 4) };
                line.Children.Add(Ui.Say(w.Number(++n), 14.5, "bold").At(0, 0, 14));
                line.Children.Add(Ui.Say(step, 14.5));
                steps.Children.Add(line);
            }
            var missing = Ui.Say(w.TelegramMissing, 14.5, "medium").At(0, 10, 0, 0);
            missing.Visibility = Visibility.Collapsed;
            var button = Ui.Button(this, w.OpenTelegram, () =>
            {
                bool there = link.StartsWith("tg://webproxy?");
                try { if (there && testProxy == 0) Process.Start(new ProcessStartInfo(link) { UseShellExecute = true })?.Dispose(); }
                catch (Win32Exception) { there = false; }
                missing.Visibility = there ? Visibility.Collapsed : Visibility.Visible;
            }, "InkButton");
            return Frame(w.Telegram, true, Ui.Say(w.TelegramText, 14.5).At(0, 0, 0, 12), Ui.Card(steps), button, missing,
                Ui.Say(w.TelegramOld, 14.5, "", "Soft").At(0, 12, 0, 0), Ui.Say(w.TelegramOnly, 12.5, "", "Soft").At(0, 10, 0, 0));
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

        string linkProblem = "", scannedLink = "";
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
            var content = new List<UIElement> { Ui.Say(store.Link == "" ? w.WelcomeHint : w.AddHint, 14.5, "", "Soft").At(0, 0, 0, 14), field, problemText, buttons, codes };
            bool first = store.Link == "";
            if (first) content.Add(LanguageChoice().At(0, 30, 0, 0));
            return Frame(first ? w.Welcome : w.AddServer, !first, content.ToArray());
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
            var finder = new Border { Height = 330, CornerRadius = new CornerRadius(28), Background = new SolidColorBrush(Color.FromRgb(23, 33, 36)) };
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
                if (page == Page.Link) Go(Page.Home);
            }
            Redraw();
        }

        FrameworkElement LanguageChoice() => Ui.Choice(this, Words.Languages, store.Language, language =>
        {
            store.Language = store.Spoken = language;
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
            FrameworkElement exit = null, subscription = null, other = null;
            var sites = account.Object("sites");
            if (sites != null && sites.Count > 1)
            {
                var options = new[] { ("", w.Automatic) }.Concat(sites.Keys.OrderByDescending(k => k, StringComparer.Ordinal).Select(k => (k, SiteName(k)))).ToArray();
                exit = Ui.Card(Ui.Lines(w.Exit, store.Pin == "" ? w.ExitHint : w.ExitPinned).At(0, 5, 0, 9), Ui.Choice(this, options, store.Pin == "" ? store.Prefer : store.Pin, key => // with a path chosen by hand no country is marked
                {
                    store.Pin = "";
                    store.Prefer = key;
                    store.Save();
                    engine.Tell(new { cmd = "prefer", prefer = Prefer });
                }).At(0, 0, 0, 7));
            }
            bool messages = account.Flag("has_text"), telegram = account.Text("telegram") != "";
            if (messages || telegram) other = Ui.Card(
                messages ? Ui.Switch(this, w.TextMode, w.TextModeHint, store.Text, on => Dispatcher.BeginInvoke(new Action(() => SetText(on)))) : null,
                telegram ? Ui.Line(this, w.Telegram, Ui.Say(w.TelegramHint, 12.5, "", "Soft"), true, () => { above = Page.Settings; Go(Page.Telegram); }) : null);
            if (account != null)
            {
                long quota = account.Number("quota"), expire = account.Number("expire");
                string mark = w.Rtl ? "\u200F" : ""; // keeps a Latin name and the number after it in order
                string text = mark + account.Text("name") + mark + " · " + w.Usage(w.Size(account.Number("used")), quota > 0 ? w.Size(quota) : null) + "\n" + w.Until(expire > 0 ? w.Date(expire) : null);
                if (account.Flag("foreign")) text = (account.Text("name") != "" ? mark + account.Text("name") + mark + "\n" : "") + w.Foreign;
                subscription = Ui.Line(this, w.Subscription, Ui.Say(text, 12.5, "", "Soft"), false, null);
            }
            var check = Ui.Say("", 12.5, "", "Soft");
            var list = new UIElement[]
            {
                Ui.Card(Ui.Say(w.Language, 15, "medium").At(0, 5, 0, 9), LanguageChoice().At(0, 0, 0, 7)), exit, other,
                Ui.Card(Ui.Switch(this, w.LocalSkip, w.LocalSkipHint, store.LocalSkip, on => { store.LocalSkip = on; store.Save(); Restart(); }),
                    Ui.Switch(this, w.StartWithWindows, w.StartWithWindowsHint, store.StartWithWindows, on =>
                    {
                        store.StartWithWindows = on; // Windows always starts the app, which ends at once when this is off
                        store.Save();
                    })),
                Ui.Card(subscription, Ui.Line(this, w.Servers, Ui.Say(w.ServersCount(store.Servers.Count), 12.5, "", "Soft"), true, () => { above = Page.Settings; Go(Page.Servers); })),
                Ui.Card(Ui.Line(this, w.Version + " " + w.Release(Program.Version), check, false, () =>
                    {
                        if (checking) return;
                        checking = true;
                        engine.Send(new { cmd = "check", dir = Folder });
                        Redraw();
                    }),
                    Ui.Line(this, w.Source, Ui.Say(w.SourceHint, 12.5, "", "Soft"), false, Program.Source == "" ? (Action)null : () => Process.Start(new ProcessStartInfo("explorer.exe", Program.Source)))),
                Ui.Say(w.Designed, 12.5, "", "Soft").At(18, 4, 0, 0),
            };
            refresh = () => check.Text = checking ? "…" : checkState == "" ? w.CheckUpdate : checkState == "newest" ? w.UpToDate : w.NoAnswer;
            return Frame(w.Settings, true, list);
        }
    }
}
