# Maple VPN

A small VPN app for Android and Windows, in English, Persian, Azerbaijani, Turkish, Russian and Chinese. One tap connects. The app measures every path to your own
servers while you use it and moves to the fastest one that works, without dropping what you are doing.

You need a link from the person who runs your server. Paste it, scan its QR code with the camera, or open a picture of
the code. The app does not sell or offer access to any server.

Designed and developed by **Davood**.

**[فارسی](#فارسی)**

## Install

Get the newest version from [Releases](../../releases/latest).

| Device | File |
| --- | --- |
| Android phone (7.0 or newer) | `MapleVPN-<version>.apk` |
| Older 32-bit Android phone | `MapleVPN-<version>-old-phones.apk` |
| Windows 10 or 11 (64-bit) | `MapleVPN-<version>.msi` |

After that the app updates itself: it shows a message when a new version is out, and one tap installs it. Every update
is signed. The app refuses files with another signature, wherever they come from.

Windows does not know the publisher, because the installer has no paid certificate, and may warn you. On Windows the
engine is a service, "Maple VPN": only it has the rights that a VPN needs, the window has none. Uninstalling the app in
the settings of Windows removes both, and everything that they have stored.

Links and QR codes of other servers work too: vless, vmess, trojan, ss, hysteria2 and tuic. The owner of such a server can
see which websites you open.

## How the path is chosen

* Paths that fail together (same protocol or same server) are one class. The best path of each class gets a short
  download test, because a path can answer quickly and still be slow.
* The running path is watched through your real traffic. Frozen connections are noticed within seconds.
* When a path dies, its connections are closed at once, so apps reconnect over the next path.
* A phone that is not used sends almost nothing.

The code is in [`engine/smart`](engine/smart).

## Build

You need Go 1.26, the Android SDK and NDK r28, a JDK 21 and the .NET SDK (for the Windows window).

```bash
export MAPLE_BUILD=/path/to/build-folder
git clone --depth 1 --branch v1.14.4 https://github.com/SagerNet/sing-box "$MAPLE_BUILD/sing-box"
export TAGS=$(tr -d '\n' < build-tags.txt)
bash engine/build.sh all        # engine for both systems, into $MAPLE_BUILD/out
bash windows/build.sh           # MapleVPN.msi and MapleBridge.msi, on Windows
(cd android && ./gradlew :app:assembleDebug)
```

The texts of both apps are in [`words`](words), one file per language. `python check-words.py` finds missing ones.

`release.sh` builds the signed files of a release. It needs your own keys in `signing/`.

## What your server has to offer

The link has the form `https://<your server>/s/<secret>`. Below it the app reads `app.json` (the list of paths) and sends
problem reports to `report`. The format is described in [`engine/core/profile.go`](engine/core/profile.go).

## Licence

GPL-3.0-or-later, see [LICENSE](LICENSE). The engine is built on [sing-box](https://github.com/SagerNet/sing-box)
(GPL-3.0-or-later). Maple VPN is a separate project: the authors of sing-box did not make it and do not endorse it.
The emergency mode speaks the protocol of [dnstt](https://www.bamsoftware.com/software/dnstt/) (CC0) with [kcp-go](https://github.com/xtaci/kcp-go) (MIT)
and [noise](https://github.com/flynn/noise) (BSD).
QR codes are read with [gozxing](https://github.com/makiuchi-d/gozxing) (MIT), a port of
[ZXing](https://github.com/zxing/zxing) (Apache-2.0). The font is [Vazirmatn](https://github.com/rastikerdar/vazirmatn) (SIL Open Font License 1.1,
[text](design/Vazirmatn-OFL.txt)).

## فارسی

<div dir="rtl">

یک برنامهٔ ساده برای اندروید و ویندوز، به فارسی و انگلیسی، که با یک لمس وصل می‌شود. برنامه همهٔ راه‌های رسیدن به سرور
خودتان را هنگام استفاده می‌سنجد و خودش به سریع‌ترین راهی می‌رود که کار می‌کند.

برای استفاده باید از کسی که سرور را اداره می‌کند یک لینک گرفته باشید. لینک را بچسبانید، بارکد آن را با دوربین اسکن کنید، یا عکس
بارکد را باز کنید. این برنامه هیچ سروری نمی‌فروشد و در اختیار نمی‌گذارد.

آخرین نسخه را از [این صفحه](../../releases/latest) بگیرید. بعد از آن برنامه خودش خبر نسخهٔ جدید را می‌دهد و با یک لمس نصب می‌کند.

طراحی و توسعه: **Davood**

</div>
