using System;
using System.Diagnostics;
using System.IO;
using System.Linq;
using System.Reflection;
using System.Security.AccessControl;
using System.Security.Principal;
using System.Threading;
using System.Windows;

namespace Maple
{
    static class Program
    {
        /// <summary>Installing, updating and removing is the work of Windows itself, see installer.py.</summary>
        [STAThread]
        static int Main(string[] args)
        {
            if (args.Length > 1 && args[0] == "--test") return Test(args); // nothing has to be installed, no VPN interface
            if (args.Contains("--leave")) return AskToLeave();
            if (args.Contains("--forget")) return Forget();
            bool automatic = args.Contains("--autostart");
            if (automatic)
            {
                var store = Store.Load();
                if (store.Link == "" || !store.StartWithWindows) return 0;
            }
            using (var only = new Mutex(true, "Local\\MapleVPN-running", out bool first))
            {
                if (!first)
                {
                    using (var show = Signal("show")) show.Set();
                    return 0;
                }
                return Open(null, null, automatic, automatic || args.Contains("--connect"), 0);
            }
        }

        public static string Version => Assembly.GetExecutingAssembly().GetName().Version.ToString(3);

        /// <summary>Where the source code is; set by build.sh.</summary>
        public static string Source => Assembly.GetExecutingAssembly().GetCustomAttributes<AssemblyMetadataAttribute>().FirstOrDefault(a => a.Key == "Source")?.Value ?? "";

        static int Open(string engine, string pipe, bool hidden, bool connect, int testProxy)
        {
            var app = new Application { ShutdownMode = ShutdownMode.OnExplicitShutdown };
            app.DispatcherUnhandledException += (s, e) =>
            {
                e.Handled = true; // whatever goes wrong with the window must not end the VPN
                try { File.AppendAllText(Path.Combine(Store.Folder, "window.log"), DateTime.Now + " " + e.Exception + "\r\n\r\n"); }
                catch (Exception) { }
            };
            var window = new MainWindow(new Engine(app.Dispatcher, engine, pipe), testProxy);
            if (hidden) window.WaitForWindows();
            Listen("show", () => window.Appear());
            Listen("quit", () => window.Leave());
            app.SessionEnding += (s, e) => window.Leave();
            if (Environment.GetCommandLineArgs().Contains("--away")) // a test must not get in the way of the person at the computer
                (window.ShowActivated, window.WindowStartupLocation, window.Left, window.Top) = (false, WindowStartupLocation.Manual, -4000, 100);
            if (!hidden) window.Appear();
            if (connect) window.Connect();
            return app.Run();
        }

        static void Listen(string name, Action action)
        {
            var signal = Signal(name);
            ThreadPool.RegisterWaitForSingleObject(signal, (s, timeout) => Application.Current?.Dispatcher.BeginInvoke(action), null, -1, name == "quit");
        }

        /// <summary>"show" and "quit" reach the copy that is already running.</summary>
        static EventWaitHandle Signal(string name)
        {
            var rights = new EventWaitHandleSecurity();
            rights.AddAccessRule(new EventWaitHandleAccessRule(new SecurityIdentifier(WellKnownSidType.BuiltinAdministratorsSid, null), EventWaitHandleRights.FullControl, AccessControlType.Allow));
            rights.AddAccessRule(new EventWaitHandleAccessRule(WindowsIdentity.GetCurrent().User, EventWaitHandleRights.FullControl, AccessControlType.Allow));
            return new EventWaitHandle(false, name == "quit" ? EventResetMode.ManualReset : EventResetMode.AutoReset, "Local\\MapleVPN-" + name, out _, rights);
        }

        /// <summary>
        /// The installer is about to replace this file. Returns when the running copy has really ended, because Windows would
        /// wait half a minute for a file that is still in use.
        /// </summary>
        static int AskToLeave()
        {
            using (var me = Process.GetCurrentProcess())
            using (var quit = Signal("quit"))
            {
                quit.Set();
                var until = DateTime.UtcNow.AddSeconds(8);
                foreach (var p in Process.GetProcessesByName(me.ProcessName).Where(p => p.Id != me.Id && p.SessionId == me.SessionId))
                    try { p.WaitForExit(Math.Max(0, (int)(until - DateTime.UtcNow).TotalMilliseconds)); }
                    catch (Exception) { } // it has just ended
                quit.Reset();
            }
            return 0;
        }

        /// <summary>The app is being removed: the personal link does not stay behind.</summary>
        static int Forget()
        {
            try { Directory.Delete(Store.Folder, true); }
            catch (Exception) { }
            return 0;
        }

        /// <summary>
        /// --test folder [port] [--pipe name] [--connect] [--away]: the window with its data in a folder, and a local proxy
        /// instead of the VPN interface. The engine is the program beside this one, or one that waits at a pipe.
        /// </summary>
        static int Test(string[] args)
        {
            int at = Array.IndexOf(args, "--pipe");
            Store.Folder = Path.GetFullPath(args[1]);
            Store.EngineFolder = Path.Combine(Store.Folder, at < 0 ? "engine" : WindowsIdentity.GetCurrent().User.Value);
            Directory.CreateDirectory(Store.EngineFolder);
            string engine = Path.Combine(Path.GetDirectoryName(Assembly.GetExecutingAssembly().Location), "maple-engine.exe");
            return Open(at < 0 ? engine : null, at < 0 ? null : args[at + 1], false, args.Contains("--connect"), args.Length > 2 && int.TryParse(args[2], out int port) ? port : 27891);
        }
    }
}
