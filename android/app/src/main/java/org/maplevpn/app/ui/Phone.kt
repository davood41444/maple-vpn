package org.maplevpn.app.ui

import android.annotation.SuppressLint
import android.content.Context
import android.content.Intent
import android.net.Uri
import android.os.Build
import android.os.PowerManager
import android.provider.Settings
import android.telephony.TelephonyManager
import androidx.core.content.getSystemService

/** What a problem report says about the phone, and the phone's battery setting. */
object Phone {
    fun describe(context: Context): String {
        val provider = context.getSystemService<TelephonyManager>()?.networkOperatorName.orEmpty()
        return listOf("${Build.MANUFACTURER} ${Build.MODEL}", provider).filter { it.isNotBlank() }.joinToString(", ")
    }

    fun runsInBackground(context: Context) =
        context.getSystemService<PowerManager>()?.isIgnoringBatteryOptimizations(context.packageName) ?: true

    @SuppressLint("BatteryLife") // a VPN that sleeps is a broken connection
    fun askForBackground(context: Context) {
        runCatching { context.startActivity(Intent(Settings.ACTION_REQUEST_IGNORE_BATTERY_OPTIMIZATIONS, Uri.parse("package:org.maplevpn.app"))) }
            .onFailure { runCatching { context.startActivity(Intent(Settings.ACTION_IGNORE_BATTERY_OPTIMIZATION_SETTINGS)) } }
    }
}
