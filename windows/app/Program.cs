using System;
using System.ComponentModel;
using System.Diagnostics;
using System.IO;
using System.Linq;
using System.Threading;
using System.Windows;

namespace Maple
{
    static class Program
    {
        [STAThread]
        static int Main(string[] args)
        {
            if (args.Length > 1 && args[0] == "--test") return Test(args); // no installation, no VPN interface
            if (args.Contains("--uninstall")) return Uninstall(args);
            if (!Setup.Installed)
            {
                if (!Setup.Elevated) return Elevate(args);
                try { Setup.Install(); }
                catch (Exception e)
                {
                    MessageBox.Show(Words.Of(Store.Load().Language).InstallFailed + "\n\n" + e.Message, "Maple VPN", MessageBoxButton.OK, MessageBoxImage.Error);
                    return 1;
                }
                Process.Start(new ProcessStartInfo(Setup.Exe, string.Join(" ", args)) { UseShellExecute = false });
                return 0;
            }
            if (!Setup.Elevated) return Setup.RunOpenTask() ? 0 : Elevate(args);

            using (var only = new Mutex(true, "Local\\MapleVPN-running", out bool first))
            {
                if (!first)
                {
                    using (var show = Setup.Signal("show")) show.Set();
                    return 0;
                }
                Setup.RemoveOldUpdate();
                bool automatic = args.Contains("--autostart");
                return Open(Setup.EngineExe, automatic, automatic || args.Contains("--connect"), 0);
            }
        }

        static int Open(string engine, bool hidden, bool connect, int testProxy)
        {
            var app = new Application { ShutdownMode = ShutdownMode.OnExplicitShutdown };
            app.DispatcherUnhandledException += (s, e) =>
            {
                e.Handled = true; // whatever goes wrong with the window must not end the VPN
                try { File.AppendAllText(Path.Combine(Store.Folder, "window.log"), DateTime.Now + " " + e.Exception + "\r\n\r\n"); }
                catch (Exception) { }
            };
            var window = new MainWindow(engine, testProxy);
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
            var signal = Setup.Signal(name);
            ThreadPool.RegisterWaitForSingleObject(signal, (s, timeout) => Application.Current?.Dispatcher.BeginInvoke(action), null, -1, name == "quit");
        }

        static int Elevate(string[] args)
        {
            try { Process.Start(new ProcessStartInfo(Setup.Self, string.Join(" ", args)) { UseShellExecute = true, Verb = "runas" }); }
            catch (Win32Exception) { return 1; } // the user said no
            return 0;
        }

        static int Uninstall(string[] args)
        {
            if (!Setup.Elevated) return Elevate(args);
            var w = Words.Of(Store.Load().Language);
            if (MessageBox.Show(w.UninstallText, "Maple VPN", MessageBoxButton.OKCancel, MessageBoxImage.Question) != MessageBoxResult.OK) return 1;
            Setup.Uninstall();
            return 0;
        }

        /// <summary>--test folder [port] [--connect] [--away]: the window with its data in a folder, and a local proxy instead of the VPN interface.</summary>
        static int Test(string[] args)
        {
            Store.Folder = Path.GetFullPath(args[1]);
            Directory.CreateDirectory(Store.Folder);
            string engine = Path.Combine(Store.Folder, "maple-engine.exe");
            Setup.WriteEngine(engine);
            return Open(engine, false, args.Contains("--connect"), args.Length > 2 && int.TryParse(args[2], out int port) ? port : 27891);
        }
    }
}
