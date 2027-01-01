using System;
using System.Diagnostics;
using System.Linq;
using System.Reflection;
using System.Threading;
using System.Windows;

namespace Maple
{
    /// <summary>The window of Maple Bridge. The bridge itself is a service and does not need it: see engine/desktop/bridge.go.</summary>
    static class Program
    {
        public static string Version => Assembly.GetExecutingAssembly().GetName().Version.ToString(3);

        [STAThread]
        static int Main(string[] args)
        {
            if (args.Contains("--leave")) return AskToLeave();
            Engine.Service = "MapleBridge";
            int at = Array.IndexOf(args, "--pipe"); // a test, nothing has to be installed
            string pipe = at < 0 ? @"ProtectedPrefix\LocalService\MapleBridge" : args[at + 1];
            using (new Mutex(true, "Local\\MapleBridge-running" + (at < 0 ? "" : pipe), out bool first))
            using (var show = new EventWaitHandle(false, EventResetMode.AutoReset, "Local\\MapleBridge-show" + (at < 0 ? "" : pipe)))
            {
                if (!first) { show.Set(); return 0; }
                var app = new Application();
                app.DispatcherUnhandledException += (s, e) => e.Handled = true; // the bridge goes on anyway
                var window = new BridgeWindow(new Engine(app.Dispatcher, null, pipe), args.Contains("--fa") ? "fa" : args.Contains("--en") ? "en" : null);
                ThreadPool.RegisterWaitForSingleObject(show, (s, timeout) => app.Dispatcher.BeginInvoke(new Action(window.Appear)), null, -1, false);
                if (args.Contains("--away")) // a test must not get in the way of the person at the computer
                    (window.ShowActivated, window.WindowStartupLocation, window.Left, window.Top) = (false, WindowStartupLocation.Manual, -4000, 100);
                return app.Run(window);
            }
        }

        /// <summary>The installer is about to replace this file.</summary>
        static int AskToLeave()
        {
            using (var me = Process.GetCurrentProcess())
                foreach (var p in Process.GetProcessesByName(me.ProcessName).Where(p => p.Id != me.Id && p.SessionId == me.SessionId))
                    try { p.CloseMainWindow(); p.WaitForExit(5000); }
                    catch (Exception) { } // it has just ended
            return 0;
        }
    }
}
