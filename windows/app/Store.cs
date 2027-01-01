using System;
using System.Collections.Generic;
using System.Globalization;
using System.IO;
using System.Text;
using System.Web.Script.Serialization;

namespace Maple
{
    public class Server
    {
        public string Link = "", Name = "";
        public bool Foreign; // not our own subscription
    }

    /// <summary>The settings of this computer, in %LOCALAPPDATA%\Maple VPN\settings.json.</summary>
    class Store
    {
        public string Link = "";
        public string Language = "";        // the one in use
        public string Spoken = "";          // the one the user has chosen, "" = the one of Windows
        public List<Server> Servers = new List<Server>(); // every link the user has added; Link is the one in use
        public string Prefer = "";          // exit country, "" = automatic
        public string Pin = "";             // one path chosen by hand, "path:" and its name; counts more than the country
        public bool LocalSkip = true;       // Iranian sites around the VPN
        public bool StartWithWindows = true;
        public bool Text;                   // the emergency mode for text messages; ends when the user disconnects or goes back to normal
        public string SeenNotice = "";
        public string SeenTelegram = "";    // the link of the page about Telegram that the user has seen; a new one is offered again
        public bool TrayHintShown;
        public long ToldUpdateAt;
        public string ToldUpdate = "";      // the new version of which a balloon has told
        public long UpdateChecked;

        public static string Folder = Path.Combine(Environment.GetFolderPath(Environment.SpecialFolder.LocalApplicationData), "Maple VPN");
        public static string EngineFolder; // only in tests
        static string FileName => Path.Combine(Folder, "settings.json");

        public static Store Load()
        {
            Store s = null;
            try { s = new JavaScriptSerializer().Deserialize<Store>(File.ReadAllText(FileName, Encoding.UTF8)); }
            catch (Exception) { }
            s = s ?? new Store();
            s.Servers = s.Servers ?? new List<Server>();
            // versions before 1.7 knew only two languages and wrote down which one they had taken
            if (s.Spoken == "" && s.Language == "en" && Words.OfWindows() != "fa") s.Language = "";
            if (s.Spoken != "") s.Language = s.Spoken;
            else if (s.Language == "") s.Language = Words.OfWindows();
            return s;
        }

        public void Save()
        {
            Directory.CreateDirectory(Folder);
            string next = FileName + ".new";
            File.WriteAllText(next, new JavaScriptSerializer().Serialize(this), new UTF8Encoding(false));
            if (File.Exists(FileName)) File.Replace(next, FileName, null);
            else File.Move(next, FileName);
        }
    }

    /// <summary>Loose JSON objects, the way the engine sends them.</summary>
    static class Json
    {
        static readonly JavaScriptSerializer Reader = new JavaScriptSerializer { MaxJsonLength = 8 << 20 };

        public static Dictionary<string, object> Parse(string text) => Reader.Deserialize<Dictionary<string, object>>(text);
        public static string Write(object o) => Reader.Serialize(o);

        public static string Text(this Dictionary<string, object> o, string key) =>
            o != null && o.TryGetValue(key, out var v) && v != null ? Convert.ToString(v, CultureInfo.InvariantCulture) : "";

        public static long Number(this Dictionary<string, object> o, string key) =>
            o != null && o.TryGetValue(key, out var v) && v != null ? Convert.ToInt64(v, CultureInfo.InvariantCulture) : 0;

        public static bool Flag(this Dictionary<string, object> o, string key) => o != null && o.TryGetValue(key, out var v) && v is bool b && b;

        public static Dictionary<string, object> Object(this Dictionary<string, object> o, string key) =>
            o != null && o.TryGetValue(key, out var v) ? v as Dictionary<string, object> : null;

        public static IEnumerable<Dictionary<string, object>> List(this Dictionary<string, object> o, string key)
        {
            if (o == null || !o.TryGetValue(key, out var v) || !(v is System.Collections.IEnumerable list)) yield break;
            foreach (var item in list) if (item is Dictionary<string, object> d) yield return d;
        }
    }
}
