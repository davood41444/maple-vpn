using System;
using System.Collections.Concurrent;
using System.Collections.Generic;
using System.Diagnostics;
using System.IO;
using System.IO.Pipes;
using System.Security.Principal;
using System.ServiceProcess;
using System.Text;
using System.Threading;
using System.Windows.Threading;

namespace Maple
{
    /// <summary>
    /// maple-engine.exe, the VPN itself. It is a Windows service, because a VPN needs rights that this window does not
    /// have. It is told what to do, and answers, with one JSON object per line. It ends the VPN when this program ends,
    /// however that happens, because the pipe between them ends then.
    /// </summary>
    class Engine
    {
        public static string Service = "MapleVPN"; // Maple Bridge has its own
        const string ServicePipe = @"ProtectedPrefix\Administrators\MapleVPN";

        readonly Dispatcher ui;
        readonly string program, pipe;
        readonly BlockingCollection<(string line, bool needed)> commands = new BlockingCollection<(string, bool)>();
        volatile Link link; // null while there is no engine
        volatile bool closed;

        /// <summary>When Windows has just started, the service may come later than this window.</summary>
        public TimeSpan Patience = TimeSpan.FromSeconds(8);

        /// <summary>
        /// An answer or a status line, on the thread of the window. "exit" when the engine has died, "unreachable" with an
        /// error when there is none.
        /// </summary>
        public event Action<string, Dictionary<string, object>> Said;

        /// <summary>Only tests name a <paramref name="program"/> to start, or another <paramref name="pipe"/>, instead of the service.</summary>
        public Engine(Dispatcher ui, string program = null, string pipe = null)
        {
            this.ui = ui;
            this.program = program;
            this.pipe = pipe ?? ServicePipe;
            new Thread(Work) { IsBackground = true, Name = "engine" }.Start();
        }

        class Link
        {
            public Stream Output;
            public StreamWriter Input;
            public Process Process;
        }

        /// <summary>Commands arrive in the order in which they were sent.</summary>
        public void Send(object command) { if (!closed) commands.Add((Json.Write(command), true)); }

        /// <summary>The same for what only matters to an engine that is there already.</summary>
        public void Tell(object command) { if (!closed) commands.Add((Json.Write(command), false)); }

        void Work()
        {
            foreach (var (line, needed) in commands.GetConsumingEnumerable())
            {
                var to = link;
                if (to == null)
                {
                    if (!needed) continue;
                    string error = Open(out to);
                    if (error != null)
                    {
                        while (commands.TryTake(out _)) { } // they would only wait for the same thing again
                        Raise(null, "unreachable", new Dictionary<string, object> { ["error"] = error });
                        continue;
                    }
                }
                try { to.Input.WriteLine(line); }
                catch (Exception) { } // it has just died, the other thread notices
            }
        }

        string Open(out Link to)
        {
            to = null;
            try
            {
                to = program == null ? Call() : Run();
            }
            catch (Exception) { return "missing"; } // the file is not there (a virus scanner?)
            if (to == null) return Reason();
            link = to;
            var from = to;
            new Thread(() => Listen(from)) { IsBackground = true, Name = "answers" }.Start();
            return null;
        }

        Link Call()
        {
            var until = DateTime.UtcNow + Patience;
            Patience = TimeSpan.FromSeconds(8);
            while (!closed)
            {
                // the service lets us read and write, but not make a pipe with its name, which the simple constructor would ask for
                var stream = new NamedPipeClientStream(".", pipe, PipeAccessRights.ReadWrite | PipeAccessRights.Synchronize, PipeOptions.Asynchronous, TokenImpersonationLevel.Identification, HandleInheritability.None);
                try
                {
                    stream.Connect(60);
                    return new Link { Output = stream, Input = Writer(stream) };
                }
                catch (Exception) { stream.Dispose(); }
                if (DateTime.UtcNow > until) break;
                Thread.Sleep(200); // Connect itself waits with a busy loop
            }
            return null;
        }

        /// <summary>The service serves one window at a time; another user of this computer may have the VPN open.</summary>
        static string Reason()
        {
            try
            {
                using (var service = new ServiceController(Service)) return service.Status == ServiceControllerStatus.Running ? "busy" : "missing";
            }
            catch (Exception) { return "missing"; }
        }

        Link Run()
        {
            var p = Process.Start(new ProcessStartInfo(program)
            {
                UseShellExecute = false, CreateNoWindow = true, RedirectStandardInput = true, RedirectStandardOutput = true,
                RedirectStandardError = true, WorkingDirectory = Path.GetDirectoryName(program),
            });
            p.ErrorDataReceived += (s, e) => { }; // keeps the pipe from filling up; the log is in engine.log
            p.BeginErrorReadLine();
            return new Link { Output = p.StandardOutput.BaseStream, Input = Writer(p.StandardInput.BaseStream), Process = p };
        }

        static StreamWriter Writer(Stream to) => new StreamWriter(to, new UTF8Encoding(false)) { AutoFlush = true, NewLine = "\n" };

        void Listen(Link from)
        {
            try
            {
                using (var lines = new StreamReader(from.Output, new UTF8Encoding(false)))
                    for (string line; (line = lines.ReadLine()) != null;)
                    {
                        if (line == "") continue;
                        Dictionary<string, object> o;
                        try { o = Json.Parse(line); }
                        catch (Exception) { continue; }
                        Raise(from, o.Text("ev"), o);
                    }
            }
            catch (Exception) { } // the engine is gone
            if (link == from) link = null;
            Raise(from, "exit", null);
        }

        void Raise(Link from, string name, Dictionary<string, object> o) =>
            ui.BeginInvoke(new Action(() => { if (!closed) Said?.Invoke(name, o); }));

        public void Quit()
        {
            closed = true;
            commands.CompleteAdding();
            var last = link;
            link = null;
            if (last == null) return;
            try
            {
                last.Input.Close(); // it takes the VPN interface down
                if (last.Process != null && !last.Process.WaitForExit(5000)) last.Process.Kill();
            }
            catch (Exception) { }
        }
    }
}
