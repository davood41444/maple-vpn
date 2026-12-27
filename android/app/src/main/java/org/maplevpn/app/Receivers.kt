package org.maplevpn.app

import android.app.AlarmManager
import android.app.PendingIntent
import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import android.content.pm.PackageInstaller
import android.os.SystemClock
import androidx.core.content.IntentCompat
import androidx.core.content.getSystemService
import vpn.maple.mobile.Mobile

/** Switches the VPN on again after a restart of the phone, and after an update of this app. */
class BootReceiver : BroadcastReceiver() {
    override fun onReceive(context: Context, intent: Intent) {
        val updated = intent.action == Intent.ACTION_MY_PACKAGE_REPLACED
        val booted = intent.action == Intent.ACTION_BOOT_COMPLETED && Store.startWithPhone
        if ((updated || booted) && Store.wanted && Vpn.ready(context)) {
            runCatching { Vpn.start(context) }
        }
    }
}

/**
 * Brings the VPN back after the phone ended this app in the background. Android promises to do that, but forgets it when
 * it sees the VPN interface close before it sees the app end. The running service moves this alarm ahead all the time,
 * so it only rings when the service is gone. It does not wake a sleeping phone.
 */
class Guard : BroadcastReceiver() {
    override fun onReceive(context: Context, intent: Intent) {
        if (!Store.wanted) return
        set(context, 60_000) // once more if the start fails
        if (!Mobile.running() && Vpn.status.value.phase == Phase.Off && Vpn.ready(context)) runCatching { Vpn.start(context) }
    }

    companion object {
        fun set(context: Context, delay: Long = 20_000) {
            val alarm = PendingIntent.getBroadcast(context, 3, Intent(context, Guard::class.java), PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE)
            context.getSystemService<AlarmManager>()?.set(AlarmManager.ELAPSED_REALTIME, SystemClock.elapsedRealtime() + delay, alarm)
        }
    }
}

/** The system reports here how the installation of an update goes. */
class InstallReceiver : BroadcastReceiver() {
    override fun onReceive(context: Context, intent: Intent) {
        if (intent.getIntExtra(Updates.SESSION, -1) != Updates.session) return // of an installation that was given up
        val status = intent.getIntExtra(PackageInstaller.EXTRA_STATUS, PackageInstaller.STATUS_FAILURE)
        Store.installed += " " + status + " " + intent.getStringExtra(PackageInstaller.EXTRA_STATUS_MESSAGE).orEmpty().take(200)
        when (status) {
            PackageInstaller.STATUS_PENDING_USER_ACTION ->
                IntentCompat.getParcelableExtra(intent, Intent.EXTRA_INTENT, Intent::class.java)?.let {
                    runCatching { Updates.ask(it) }.onFailure { Updates.failed("install") }
                }

            PackageInstaller.STATUS_SUCCESS -> Unit // the new version takes over
            PackageInstaller.STATUS_FAILURE_ABORTED -> Updates.failed("stopped") // by the user, or by a message that looks like the only way
            else -> Updates.failed("install")
        }
    }
}
