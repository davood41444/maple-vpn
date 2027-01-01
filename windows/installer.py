"""Makes the installer, a Windows Installer package: installer.py <window.exe> <engine.exe> <version> <target.msi>

Windows itself does the work. It puts the two programs into Program Files, runs the engine as a service, makes two
shortcuts and starts the window with Windows. This script only describes that, in the tables of the package. It needs
nothing but Python and Windows: msi.dll writes the tables, makecab packs the files.

With --bridge at the end it is the installer of Maple Bridge, another program with the same engine.
With --for-me at the end the package is for the current user and has no service: for tests without administrator rights.
"""
import ctypes, os, shutil, struct, subprocess, sys, tempfile, uuid
from ctypes import wintypes

here = os.path.dirname(os.path.abspath(__file__))
SOURCE = "https://github.com/davood41444/maple-vpn"

msi = ctypes.WinDLL("msi")
text, number, handle = wintypes.LPCWSTR, wintypes.UINT, wintypes.ULONG
for name, arguments in {
    "MsiOpenDatabaseW": (text, ctypes.c_void_p, ctypes.POINTER(handle)), "MsiDatabaseOpenViewW": (handle, text, ctypes.POINTER(handle)),
    "MsiViewExecute": (handle, handle), "MsiCloseHandle": (handle,), "MsiDatabaseCommit": (handle,),
    "MsiRecordSetStringW": (handle, number, text), "MsiRecordSetInteger": (handle, number, ctypes.c_int), "MsiRecordSetStreamW": (handle, number, text),
    "MsiGetSummaryInformationW": (handle, text, number, ctypes.POINTER(handle)), "MsiSummaryInfoPersist": (handle,),
    "MsiSummaryInfoSetPropertyW": (handle, number, number, ctypes.c_int, ctypes.c_void_p, text),
    "MsiGetFileVersionW": (text, wintypes.LPWSTR, ctypes.POINTER(wintypes.DWORD), wintypes.LPWSTR, ctypes.POINTER(wintypes.DWORD)),
    "MsiGetFileHashW": (text, wintypes.DWORD, ctypes.c_void_p),
}.items():
    getattr(msi, name).argtypes = arguments
msi.MsiCreateRecord.restype = handle


def check(error):
    if error:
        raise ctypes.WinError(error)


class Package:
    def __init__(self, target):
        self.db = handle()
        check(msi.MsiOpenDatabaseW(target, 3, ctypes.byref(self.db)))  # 3 = a new one

    def run(self, sql, values=()):
        view, record = handle(), msi.MsiCreateRecord(max(len(values), 1))
        for i, v in enumerate(values, 1):
            if isinstance(v, int):
                check(msi.MsiRecordSetInteger(record, i, v))
            elif isinstance(v, bytes):  # the name of a file
                check(msi.MsiRecordSetStreamW(record, i, os.fsdecode(v)))
            elif v is not None:
                check(msi.MsiRecordSetStringW(record, i, v))
        check(msi.MsiDatabaseOpenViewW(self.db, sql, ctypes.byref(view)))
        error = msi.MsiViewExecute(view, record)
        msi.MsiCloseHandle(view), msi.MsiCloseHandle(record)
        if error:
            raise RuntimeError("%s %r: error %d" % (sql, values, error))

    def table(self, name, columns, rows):
        """columns: "Name type, ..." and, behind a bar, how many of them form the key."""
        columns, keys = columns.split("|")
        columns = [c.strip().split(" ", 1) for c in columns.split(",")]
        names = ["`%s`" % c[0] for c in columns]
        self.run("CREATE TABLE `%s` (%s PRIMARY KEY %s)" % (name, ", ".join("%s %s" % (n, c[1]) for n, c in zip(names, columns)), ", ".join(names[:int(keys)])))
        for row in rows:
            self.run("INSERT INTO `%s` (%s) VALUES (%s)" % (name, ", ".join(names), ", ".join("?" * len(names))), row)

    def close(self, summary):
        info = handle()
        check(msi.MsiGetSummaryInformationW(self.db, None, 20, ctypes.byref(info)))
        for key, v in summary.items():
            check(msi.MsiSummaryInfoSetPropertyW(info, key, 30 if isinstance(v, str) else 2 if key == 1 else 3, v if isinstance(v, int) else 0, None, v if isinstance(v, str) else None))
        check(msi.MsiSummaryInfoPersist(info))
        msi.MsiCloseHandle(info)
        check(msi.MsiDatabaseCommit(self.db))
        msi.MsiCloseHandle(self.db)


def stamp(program, version, name):
    """Go programs carry no name, version and icon: Windows shows them, and virus scanners look at them too."""
    def node(key, value=b"", is_text=False, children=()):
        out = struct.pack("<HHH", 0, len(value) // (2 if is_text else 1), is_text) + (key + "\0").encode("utf-16-le")
        for part in (value, *children):
            out += b"\0" * (-len(out) % 4) + part
        return struct.pack("<H", len(out)) + out[2:]
    a, b, c = map(int, version.split("."))
    number = (a << 16 | b, c << 16)
    said = {"CompanyName": "Davood", "FileDescription": name + " engine", "FileVersion": version, "InternalName": "maple-engine", "OriginalFilename": "maple-engine.exe",
            "LegalCopyright": "Designed and developed by Davood. Contains sing-box. GPL-3.0-or-later", "ProductName": name, "ProductVersion": version}
    info = node("VS_VERSION_INFO", struct.pack("<13I", 0xFEEF04BD, 0x10000, *number, *number, 0x3F, 0, 0x40004, 1, 0, 0, 0), False, [
        node("StringFileInfo", children=[node("040904b0", children=[node(k, (v + "\0").encode("utf-16-le"), True) for k, v in said.items()])]),
        node("VarFileInfo", children=[node("Translation", struct.pack("<HH", 0x409, 1200))])])
    ico = open(os.path.join(here, "app", "maple.ico"), "rb").read()
    count = struct.unpack_from("<H", ico, 4)[0]
    entries = [struct.unpack_from("<BBBBHHII", ico, 6 + 16 * i) for i in range(count)]
    group = ico[:6] + b"".join(struct.pack("<BBBBHHIH", *e[:7], i) for i, e in enumerate(entries, 1))
    parts = [(16, 1, info), (14, 1, group)] + [(3, i, ico[e[7]:e[7] + e[6]]) for i, e in enumerate(entries, 1)]
    k = ctypes.WinDLL("kernel32", use_last_error=True)
    k.BeginUpdateResourceW.restype, k.BeginUpdateResourceW.argtypes = wintypes.HANDLE, (text, wintypes.BOOL)
    k.UpdateResourceW.argtypes = (wintypes.HANDLE, ctypes.c_void_p, ctypes.c_void_p, wintypes.WORD, ctypes.c_char_p, wintypes.DWORD)
    k.EndUpdateResourceW.argtypes = (wintypes.HANDLE, wintypes.BOOL)
    h = k.BeginUpdateResourceW(program, True)
    if not (h and all(k.UpdateResourceW(h, kind, name, 0x409, data, len(data)) for kind, name, data in parts) and k.EndUpdateResourceW(h, False)):
        raise ctypes.WinError(ctypes.get_last_error())


def facts(file):
    """Version and language of a program, or the fingerprint of any other file: this is how Windows sees that it is damaged."""
    v, l = ctypes.create_unicode_buffer(99), ctypes.create_unicode_buffer(99)
    if msi.MsiGetFileVersionW(file, v, ctypes.byref(wintypes.DWORD(99)), l, ctypes.byref(wintypes.DWORD(99))) == 0:
        return v.value, l.value, None
    h = (ctypes.c_uint32 * 5)(20)
    check(msi.MsiGetFileHashW(file, 0, h))
    return None, None, [ctypes.c_int32(x).value for x in h[1:]]


def fresh():
    return "{%s}" % str(uuid.uuid4()).upper()


def fixed(name):
    """Always the same code for the same name: Windows finds the parts of the old version by them."""
    return "{%s}" % str(uuid.uuid5(uuid.UUID("a628167a-3f04-44c8-a0a3-3ce7ba23497f"), name)).upper()


def build(window, engine, version, target, for_me=False, bridge=False):
    name = "Maple Bridge" if bridge else "Maple VPN"
    short = name.replace(" ", "")
    stamp(engine, version, name)
    files = [("window.exe", "Window", "MAPLEBRG.EXE|MapleBridge.exe" if bridge else "MapleVPN.exe", window), ("engine.exe", "Engine", "MAPLEENG.EXE|maple-engine.exe", engine), ("licence.txt", "Licence", "LICENSE.txt", os.path.join(here, "..", "LICENSE"))]
    known = {key: facts(path) for key, _, _, path in files}
    product = name + (" Test" if for_me else "")
    root = 1 if for_me else 2  # the registry of the user, or of the computer
    really = 'REMOVE="ALL" AND NOT UPGRADINGPRODUCTCODE'  # not when a newer version takes over

    # "Leave" closes the running window before Windows looks for files in use. "Clean" and "Forget" remove what the programs
    # have stored. "Open" shows the window at the end. "Repair": the same package once more repairs the installation.
    actions = [("Repair", 51, "REINSTALL", "ALL"), ("Leave", 18 + 64, "window.exe", "--leave"),
               ("Clean", 18 + 64 + 1024 + (0 if for_me else 2048), "engine.exe", "bridge-clean" if bridge else "clean"), ("Open", 18 + 192, "window.exe", "[OPEN]")]
    order = [("Repair", "Installed AND NOT REMOVE AND NOT REINSTALL", 10), ("FindRelatedProducts", None, 25), ("LaunchConditions", None, 100), ("CostInitialize", None, 800), ("FileCost", None, 900), ("CostFinalize", None, 1000),
             ("Leave", "Installed OR OLDER", 1390), ("InstallValidate", None, 1400), ("InstallInitialize", None, 1500), ("RemoveExistingProducts", None, 1510),
             ("ProcessComponents", None, 1600), ("UnpublishFeatures", None, 1800), ("RemoveRegistryValues", None, 2600), ("RemoveShortcuts", None, 3200), ("Clean", really, 3400), ("RemoveFiles", None, 3500),
             ("InstallFiles", None, 4000), ("CreateShortcuts", None, 4500), ("WriteRegistryValues", None, 5000), ("RegisterUser", None, 6000), ("RegisterProduct", None, 6100), ("PublishFeatures", None, 6300), ("PublishProduct", None, 6400),
             ("InstallFinalize", None, 6600), ("Open", 'NOT REMOVE AND UILevel > 2', 6700)]
    properties = {"ProductName": product, "ProductVersion": version, "ProductCode": fresh(), "ProductLanguage": "1033", "Manufacturer": "Davood",
                  "UpgradeCode": fixed(product), "REBOOT": "ReallySuppress", "MSIFASTINSTALL": "1",  # without a restore point, which takes much longer than the rest
                  "SecureCustomProperties": "NEWER;OLDER;OPEN", "ARPNOMODIFY": "1", "ARPPRODUCTICON": "maple.ico", "ARPURLINFOABOUT": SOURCE}
    places = [("TARGETDIR", None, "SourceDir"), ("ProgramMenuFolder", "TARGETDIR", ".")]
    shortcuts = [("MenuShortcut", "ProgramMenuFolder", ("MAPLEBRG|" if bridge else "MAPLEVPN|") + product, "Window", "[#window.exe]", None, None, None, None, None, None, "Folder")]
    if for_me:
        places += [("LocalAppDataFolder", "TARGETDIR", "."), ("Programs", "LocalAppDataFolder", "Programs"), ("Folder", "Programs", ("MAPLEBRG|" if bridge else "MAPLEVPN|") + product)]
    else:
        properties["ALLUSERS"] = "1"
        places += [("ProgramFiles64Folder", "TARGETDIR", "."), ("DesktopFolder", "TARGETDIR", "."), ("Folder", "ProgramFiles64Folder", ("MAPLEBRG|" if bridge else "MAPLEVPN|") + product)]
        shortcuts.append(("DesktopShortcut", "DesktopFolder") + shortcuts[0][2:])
        order += [("StopServices", "VersionNT", 1900), ("DeleteServices", "VersionNT", 2000), ("InstallServices", "VersionNT", 5800), ("StartServices", "VersionNT", 5900), ("Forget", really, 3410)]
        if bridge:
            order = [x for x in order if x[0] != "Forget"] + [("Again", 'NOT REMOVE="ALL"', 5850)]
            # after a crash Windows starts it again. (The table MsiServiceConfigFailureActions is there for that, but fails: error 1939.)
            actions.append(("Again", 18 + 64 + 1024 + 2048, "engine.exe", "bridge-setup"))
        else:
            actions.append(("Forget", 18 + 64 + 1024, "window.exe", "--forget"))

    title, name, long_name, words = name, "CHAR(72) NOT NULL", "CHAR(255) NOT NULL LOCALIZABLE", "CHAR(255) LOCALIZABLE"
    with tempfile.TemporaryDirectory() as tmp:
        for key, _, _, path in files:
            shutil.copy(path, os.path.join(tmp, key))
        with open(os.path.join(tmp, "list"), "w") as f:
            f.write("\n".join([".Set Cabinet=ON", ".Set Compress=ON", ".Set CompressionType=LZX", ".Set CompressionMemory=21", ".Set MaxDiskSize=0", ".Set CabinetNameTemplate=maple.cab",
                               ".Set DiskDirectoryTemplate=.", ".Set RptFileName=nul", ".Set InfFileName=nul"] + [key for key, *_ in files]) + "\n")
        subprocess.run([os.path.join(os.environ["SystemRoot"], "System32", "makecab.exe"), "/F", "list"], cwd=tmp, check=True, stdout=subprocess.DEVNULL)

        if os.path.exists(target):
            os.remove(target)
        p = Package(target)
        p.table("Property", "Property %s, Value LONGCHAR NOT NULL LOCALIZABLE|1" % name, properties.items())
        p.table("Directory", "Directory %s, Directory_Parent CHAR(72), DefaultDir %s|1" % (name, long_name), places)
        p.table("Component", "Component %s, ComponentId CHAR(38), Directory_ %s, Attributes SHORT NOT NULL, Condition CHAR(255), KeyPath CHAR(72)|1" % (name, name),
                [(part, fixed(product + part), "Folder", 256, None, key) for key, part, _, _ in files])
        p.table("Feature", "Feature CHAR(38) NOT NULL, Feature_Parent CHAR(38), Title CHAR(64) LOCALIZABLE, Description CHAR(255) LOCALIZABLE, Display SHORT, Level SHORT NOT NULL, Directory_ CHAR(72), Attributes SHORT NOT NULL|1",
                [("Everything", None, product, None, 0, 1, None, 24)])
        p.table("FeatureComponents", "Feature_ CHAR(38) NOT NULL, Component_ %s|2" % name, [("Everything", part) for _, part, _, _ in files])
        p.table("File", "File %s, Component_ %s, FileName %s, FileSize LONG NOT NULL, Version CHAR(72), Language CHAR(20), Attributes SHORT, Sequence SHORT NOT NULL|1" % (name, name, long_name),
                [(key, part, shown, os.path.getsize(path), *known[key][:2], 512, i) for i, (key, part, shown, path) in enumerate(files, 1)])
        p.table("MsiFileHash", "File_ %s, Options SHORT NOT NULL, HashPart1 LONG NOT NULL, HashPart2 LONG NOT NULL, HashPart3 LONG NOT NULL, HashPart4 LONG NOT NULL|1" % name,
                [(key, 0, *known[key][2]) for key in known if known[key][2]])
        p.table("Media", "DiskId SHORT NOT NULL, LastSequence SHORT NOT NULL, DiskPrompt CHAR(64) LOCALIZABLE, Cabinet CHAR(255), VolumeLabel CHAR(32), Source CHAR(72)|1", [(1, len(files), None, "#maple.cab", None, None)])
        p.table("Icon", "Name %s, Data OBJECT NOT NULL|1" % name, [("maple.ico", os.fsencode(os.path.join(here, "app", "maple.ico")))])
        p.table("Shortcut", "Shortcut %s, Directory_ %s, Name CHAR(128) NOT NULL LOCALIZABLE, Component_ %s, Target %s, Arguments CHAR(255), Description %s, Hotkey SHORT, Icon_ CHAR(72), IconIndex SHORT, ShowCmd SHORT, WkDir CHAR(72)|1" % (name, name, name, name, words), shortcuts)
        if not bridge:  # the window of the bridge is only needed to change something
          p.table("Registry", "Registry %s, Root SHORT NOT NULL, Key %s, Name %s, Value LONGCHAR LOCALIZABLE, Component_ %s|1" % (name, long_name, words, name),
                  [("StartWithWindows", root, r"Software\Microsoft\Windows\CurrentVersion\Run", product, '"[#window.exe]" --autostart', "Window")])
          p.table("RemoveRegistry", "RemoveRegistry %s, Root SHORT NOT NULL, Key %s, Name %s, Component_ %s|1" % (name, long_name, words, name),
                  [("FirstInstaller", root, r"Software\Microsoft\Windows\CurrentVersion\Uninstall\MapleVPN", "-", "Window")])  # versions up to 1.1 installed themselves
        if not for_me:
            p.table("ServiceInstall", "ServiceInstall %s, Name CHAR(255) NOT NULL, DisplayName %s, ServiceType LONG NOT NULL, StartType LONG NOT NULL, ErrorControl LONG NOT NULL, LoadOrderGroup CHAR(255), Dependencies CHAR(255), StartName CHAR(255), Password CHAR(255), Arguments CHAR(255), Component_ %s, Description %s|1" % (name, words, name, words),
                    [("Service", short, title, 16, 2, 1 + 0x8000, None, None, "NT AUTHORITY\\LocalService", None, "bridge", "Engine", "Lets phones reach our own servers through this computer.") if bridge else
                     ("Service", short, title, 16, 2, 1 + 0x8000, None, None, None, None, "service", "Engine", "Carries the connection while Maple VPN is on.")])
            p.table("ServiceControl", "ServiceControl %s, Name %s, Event SHORT NOT NULL, Arguments CHAR(255), Wait SHORT, Component_ %s|1" % (name, long_name, name),
                    [("Service", short, 1 + 2 + 32 + 128, None, 1, "Engine")])  # stop and start with every change, remove at the end
        p.table("Upgrade", "UpgradeCode CHAR(38) NOT NULL, VersionMin CHAR(20), VersionMax CHAR(20), Language CHAR(255), Attributes LONG NOT NULL, Remove CHAR(255), ActionProperty %s|5" % name,
                [(properties["UpgradeCode"], "0.0.0", version, None, 1 + 256 + 512, None, "OLDER"), (properties["UpgradeCode"], version, None, None, 2, None, "NEWER")])
        p.table("LaunchCondition", "Condition CHAR(255) NOT NULL, Description %s|1" % long_name, [("NOT NEWER", "A newer version of %s is installed already." % title)])
        p.table("CustomAction", "Action %s, Type SHORT NOT NULL, Source CHAR(72), Target CHAR(255)|1" % name, actions)
        p.table("InstallExecuteSequence", "Action %s, Condition CHAR(255), Sequence SHORT|1" % name, sorted(order, key=lambda x: x[2]))
        p.run("INSERT INTO `_Streams` (`Name`, `Data`) VALUES (?, ?)", ("maple.cab", os.fsencode(os.path.join(tmp, "maple.cab"))))
        # 15: packed, long names, and whether Windows asks for administrator rights
        p.close({1: 1252, 2: "Installation Database", 3: product, 4: "Davood", 5: "Installer", 6: "%s %s. Designed and developed by Davood. Source code: %s" % (title, version, SOURCE), 7: "x64;1033", 9: fresh(), 14: 500, 15: 2 + (8 if for_me else 0), 18: "installer.py", 19: 2})


if __name__ == "__main__":
    a = sys.argv[1:]
    build(*(os.path.abspath(x) for x in a[:2]), a[2], os.path.abspath(a[3]), "--for-me" in a, "--bridge" in a)
