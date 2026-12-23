using System;
using System.Diagnostics;
using System.IO;
using System.IO.Compression;
using System.Linq;
using System.Reflection;
using System.Security.AccessControl;
using System.Security.Principal;
using System.Text;
using System.Text.RegularExpressions;
using System.Threading;
using Microsoft.Win32;

namespace Maple
{
    /// <summary>
    /// The download is one file. Started from anywhere, it puts itself into Program Files and runs from there; an update
    /// does the same over the old version.
    /// </summary>
    static class Setup
    {
        public static readonly string Folder = Path.Combine(Environment.GetFolderPath(Environment.SpecialFolder.ProgramFiles), "Maple VPN");
        public static readonly string Self = Assembly.GetExecutingAssembly().Location;
        public static readonly string Exe = Path.Combine(Folder, "MapleVPN.exe");
        public static readonly string EngineExe = Path.Combine(Folder, "maple-engine.exe");
        public static bool Installed => string.Equals(Self, Exe, StringComparison.OrdinalIgnoreCase);
        public static string Version => Assembly.GetExecutingAssembly().GetName().Version.ToString(3);

        /// <summary>Where the source code is; set by build.sh.</summary>
        public static string Source => Assembly.GetExecutingAssembly().GetCustomAttributes<AssemblyMetadataAttribute>().FirstOrDefault(a => a.Key == "Source")?.Value ?? "";

        const string OpenTask = "MapleVPN Open", LogonTask = "MapleVPN";
        const string UninstallKey = @"Software\Microsoft\Windows\CurrentVersion\Uninstall\MapleVPN";

        public static bool Elevated => new WindowsPrincipal(WindowsIdentity.GetCurrent()).IsInRole(WindowsBuiltInRole.Administrator);

        public static void Install()
        {
            string oldLink = OldLink();
            StopOthers();
            Directory.CreateDirectory(Folder);
            Retry(() => File.Copy(Self, Exe, true));
            WriteEngine(EngineExe);
            var store = Store.Load();
            if (store.Link == "" && oldLink != "") store.Link = oldLink;
            store.Save();
            WriteTasks(store.StartWithWindows);
            Shortcut(Environment.SpecialFolder.CommonPrograms);
            Shortcut(Environment.SpecialFolder.CommonDesktopDirectory);
            using (var key = Registry.LocalMachine.CreateSubKey(UninstallKey))
            {
                key.SetValue("DisplayName", "Maple VPN");
                key.SetValue("DisplayVersion", Version);
                key.SetValue("Publisher", "Maple VPN");
                key.SetValue("DisplayIcon", Exe);
                key.SetValue("InstallLocation", Folder);
                key.SetValue("UninstallString", "\"" + Exe + "\" --uninstall");
                key.SetValue("EstimatedSize", (int)((new FileInfo(Exe).Length + new FileInfo(EngineExe).Length) / 1024), RegistryValueKind.DWord);
                key.SetValue("NoModify", 1, RegistryValueKind.DWord);
                key.SetValue("NoRepair", 1, RegistryValueKind.DWord);
            }
        }

        public static void Uninstall()
        {
            StopOthers();
            Run("schtasks", "/delete /f /tn \"" + OpenTask + "\"");
            Run("schtasks", "/delete /f /tn \"" + LogonTask + "\"");
            foreach (var place in new[] { Environment.SpecialFolder.CommonPrograms, Environment.SpecialFolder.CommonDesktopDirectory })
                File.Delete(Path.Combine(Environment.GetFolderPath(place), "Maple VPN.lnk"));
            Registry.LocalMachine.DeleteSubKeyTree(UninstallKey, false);
            if (Directory.Exists(Store.Folder)) Directory.Delete(Store.Folder, true);
            // this file is still running: a hidden command removes the folder a moment later
            Process.Start(new ProcessStartInfo("cmd.exe", "/c ping -n 3 127.0.0.1 >nul & rmdir /s /q \"" + Folder + "\"")
                { UseShellExecute = false, CreateNoWindow = true, WorkingDirectory = Path.GetTempPath() });
        }

        /// <summary>Unpacks the engine that is stored inside this program.</summary>
        public static void WriteEngine(string to)
        {
            using (var packed = Assembly.GetExecutingAssembly().GetManifestResourceStream("engine.gz"))
            {
                if (packed == null) throw new FileNotFoundException("engine");
                Retry(() =>
                {
                    packed.Position = 0;
                    using (var unzip = new GZipStream(packed, CompressionMode.Decompress, true))
                    using (var file = File.Create(to)) unzip.CopyTo(file);
                });
            }
        }

        /// <summary>Ends other running copies: this version politely, the first version (it had no such signal) by force.</summary>
        static void StopOthers()
        {
            using (var quit = Signal("quit")) quit.Set();
            int me = Process.GetCurrentProcess().Id;
            foreach (var p in Process.GetProcessesByName("MapleVPN").Where(p => p.Id != me))
            {
                string folder = null;
                try { folder = Path.GetDirectoryName(p.MainModule.FileName); } catch (Exception) { }
                try { if (!p.WaitForExit(7000)) { p.Kill(); p.WaitForExit(3000); } } catch (Exception) { }
                foreach (var name in new[] { "sing-box", "maple-engine" })
                    foreach (var e in Process.GetProcessesByName(name))
                        try { if (folder != null && string.Equals(Path.GetDirectoryName(e.MainModule.FileName), folder, StringComparison.OrdinalIgnoreCase)) { e.Kill(); e.WaitForExit(3000); } }
                        catch (Exception) { }
            }
            using (var quit = Signal("quit")) quit.Reset();
        }

        /// <summary>The link of the first version: it kept link.txt beside its program.</summary>
        static string OldLink()
        {
            var folders = Process.GetProcessesByName("MapleVPN").Select(p => { try { return Path.GetDirectoryName(p.MainModule.FileName); } catch (Exception) { return null; } })
                .Concat(new[] { Path.GetDirectoryName(Self) });
            string task = Run("schtasks", "/query /xml /tn \"" + LogonTask + "\"").Item2;
            var command = Regex.Match(task, "<Command>\"?([^<\"]+)\"?</Command>");
            if (command.Success) folders = folders.Concat(new[] { Path.GetDirectoryName(command.Groups[1].Value) });
            foreach (string folder in folders.Where(f => !string.IsNullOrEmpty(f)))
            {
                try
                {
                    string link = File.ReadAllText(Path.Combine(folder, "link.txt")).Trim();
                    var m = Regex.Match(link, @"^(https://[^/\s]+/s/[\w-]{8,})(/.*)?$");
                    if (m.Success) return m.Groups[1].Value;
                }
                catch (Exception) { }
            }
            return "";
        }

        /// <summary>
        /// Two scheduled tasks start the app with administrator rights, which the VPN interface needs, without a question
        /// every time: one when the user opens it, one (optional) when Windows starts.
        /// </summary>
        public static void WriteTasks(bool startWithWindows)
        {
            WriteTask(OpenTask, "", "");
            if (startWithWindows) WriteTask(LogonTask, "--autostart", "<LogonTrigger><Enabled>true</Enabled><UserId>" + Sid + "</UserId><Delay>PT4S</Delay></LogonTrigger>");
            else Run("schtasks", "/delete /f /tn \"" + LogonTask + "\"");
        }

        static string Sid => WindowsIdentity.GetCurrent().User.Value;

        static void WriteTask(string name, string arguments, string trigger)
        {
            // the settings matter: by default Windows does not start tasks on battery, and ends them after three days
            string xml = "<?xml version=\"1.0\" encoding=\"UTF-16\"?><Task version=\"1.2\" xmlns=\"http://schemas.microsoft.com/windows/2004/02/mit/task\">" +
                "<Triggers>" + trigger + "</Triggers>" +
                "<Principals><Principal id=\"Author\"><UserId>" + Sid + "</UserId><LogonType>InteractiveToken</LogonType><RunLevel>HighestAvailable</RunLevel></Principal></Principals>" +
                "<Settings><MultipleInstancesPolicy>Parallel</MultipleInstancesPolicy><DisallowStartIfOnBatteries>false</DisallowStartIfOnBatteries>" +
                "<StopIfGoingOnBatteries>false</StopIfGoingOnBatteries><ExecutionTimeLimit>PT0S</ExecutionTimeLimit><Priority>5</Priority></Settings>" +
                "<Actions Context=\"Author\"><Exec><Command>\"" + Exe + "\"</Command>" + (arguments == "" ? "" : "<Arguments>" + arguments + "</Arguments>") + "</Exec></Actions></Task>";
            string file = Path.Combine(Folder, "task.xml");
            File.WriteAllText(file, xml, Encoding.Unicode);
            Run("schtasks", "/create /f /tn \"" + name + "\" /xml \"" + file + "\"");
            File.Delete(file);
        }

        public static bool RunOpenTask() => Run("schtasks", "/run /tn \"" + OpenTask + "\"").Item1 == 0;

        static void Shortcut(Environment.SpecialFolder place)
        {
            try
            {
                dynamic shell = Activator.CreateInstance(Type.GetTypeFromProgID("WScript.Shell"));
                dynamic link = shell.CreateShortcut(Path.Combine(Environment.GetFolderPath(place), "Maple VPN.lnk"));
                link.TargetPath = Exe;
                link.WorkingDirectory = Folder;
                link.Save();
            }
            catch (Exception) { } // without a shortcut the app still works
        }

        /// <summary>"show" and "quit" reach the copy that is already running.</summary>
        public static EventWaitHandle Signal(string name)
        {
            var rights = new EventWaitHandleSecurity();
            rights.AddAccessRule(new EventWaitHandleAccessRule(new SecurityIdentifier(WellKnownSidType.BuiltinAdministratorsSid, null), EventWaitHandleRights.FullControl, AccessControlType.Allow));
            rights.AddAccessRule(new EventWaitHandleAccessRule(WindowsIdentity.GetCurrent().User, EventWaitHandleRights.FullControl, AccessControlType.Allow));
            return new EventWaitHandle(false, name == "quit" ? EventResetMode.ManualReset : EventResetMode.AutoReset, "Local\\MapleVPN-" + name, out _, rights);
        }

        /// <summary>The file of the last update; the program that came out of it may need a moment to end.</summary>
        public static void RemoveOldUpdate()
        {
            string old = Path.Combine(Folder, "update");
            if (Directory.Exists(old)) ThreadPool.QueueUserWorkItem(_ => { try { Retry(() => Directory.Delete(old, true)); } catch (Exception) { } });
        }

        static void Retry(Action action)
        {
            for (int i = 0; ; i++)
            {
                try { action(); return; }
                catch (IOException) when (i < 12) { Thread.Sleep(400); }
                catch (UnauthorizedAccessException) when (i < 12) { Thread.Sleep(400); }
            }
        }

        static Tuple<int, string> Run(string file, string arguments)
        {
            try
            {
                using (var p = Process.Start(new ProcessStartInfo(file, arguments) { UseShellExecute = false, CreateNoWindow = true, RedirectStandardOutput = true, RedirectStandardError = true }))
                {
                    p.ErrorDataReceived += (s, e) => { };
                    p.BeginErrorReadLine();
                    string text = p.StandardOutput.ReadToEnd();
                    p.WaitForExit();
                    return Tuple.Create(p.ExitCode, text);
                }
            }
            catch (Exception) { return Tuple.Create(-1, ""); }
        }
    }
}
