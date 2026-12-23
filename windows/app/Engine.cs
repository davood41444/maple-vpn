using System;
using System.Collections.Generic;
using System.Diagnostics;
using System.IO;
using System.Text;
using System.Windows.Threading;

namespace Maple
{
    /// <summary>
    /// maple-engine.exe: the VPN itself. It is told what to do, and answers, with one JSON object per line. It stops when
    /// this program ends, however that happens, because its input ends then.
    /// </summary>
    class Engine
    {
        readonly string file;
        readonly Dispatcher ui;
        Process process;
        StreamWriter input;

        /// <summary>An answer or a status line, on the thread of the window. "exit" when the engine has died.</summary>
        public event Action<string, Dictionary<string, object>> Said;

        public Engine(string file, Dispatcher ui)
        {
            this.file = file;
            this.ui = ui;
        }

        public bool Send(object command)
        {
            try
            {
                bool died = process != null && process.HasExited;
                if (process == null || died) Run();
                if (died) ui.BeginInvoke(new Action(() => Said?.Invoke("exit", null))); // its own message comes too late now
                input.WriteLine(Json.Write(command));
                return true;
            }
            catch (Exception)
            {
                return false; // the file is missing (a virus scanner?) or the engine has just died
            }
        }

        void Run()
        {
            var info = new ProcessStartInfo(file, "\"Windows " + Environment.OSVersion.Version.ToString(3) + "\"")
            {
                UseShellExecute = false, CreateNoWindow = true, RedirectStandardInput = true, RedirectStandardOutput = true,
                RedirectStandardError = true, StandardOutputEncoding = Encoding.UTF8, WorkingDirectory = Path.GetDirectoryName(file),
            };
            var p = new Process { StartInfo = info, EnableRaisingEvents = true };
            p.OutputDataReceived += (s, e) => Heard(p, e.Data);
            p.ErrorDataReceived += (s, e) => { }; // keeps the pipe from filling up; the log is in engine.log
            p.Exited += (s, e) => Raise(p, "exit", null);
            p.Start();
            p.BeginOutputReadLine();
            p.BeginErrorReadLine();
            input = new StreamWriter(p.StandardInput.BaseStream, new UTF8Encoding(false)) { AutoFlush = true, NewLine = "\n" };
            process = p;
        }

        void Heard(Process from, string line)
        {
            if (string.IsNullOrEmpty(line)) return;
            Dictionary<string, object> o;
            try { o = Json.Parse(line); }
            catch (Exception) { return; }
            Raise(from, o.Text("ev"), o);
        }

        void Raise(Process from, string name, Dictionary<string, object> o) =>
            ui.BeginInvoke(new Action(() =>
            {
                if (from != process) return;
                if (name == "exit") process = null;
                Said?.Invoke(name, o);
            }));

        public void Quit()
        {
            var p = process;
            process = null;
            if (p == null) return;
            try
            {
                input.Close(); // it takes the VPN interface down and ends
                if (!p.WaitForExit(5000)) p.Kill();
            }
            catch (Exception) { }
        }
    }
}
