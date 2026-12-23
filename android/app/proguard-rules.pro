# The engine calls these from native code by name.
-keep class go.** { *; }
-keep class vpn.maple.** { *; }
-keep class * implements vpn.maple.mobile.Platform { *; }
