package org.maplevpn.app

import android.Manifest
import android.app.Notification
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.content.Context
import android.content.Intent
import android.content.pm.PackageManager
import android.os.Build
import androidx.core.app.NotificationCompat
import androidx.core.content.ContextCompat
import androidx.core.content.getSystemService
import java.util.Calendar

/** The permanent notification of the VPN. It changes when the path changes, not every second, to save the battery. */
object Notice {
    const val ID = 1
    const val UPDATE = "org.maplevpn.app.UPDATE"
    private const val NEWS_ID = 2
    private const val CHANNEL = "vpn"
    private const val NEWS = "updates"
    private var shown = ""

    fun channel(context: Context) {
        if (Build.VERSION.SDK_INT < 26) return
        val channel = NotificationChannel(CHANNEL, words().notificationName, NotificationManager.IMPORTANCE_LOW)
        channel.setShowBadge(false)
        val news = NotificationChannel(NEWS, words().updates, NotificationManager.IMPORTANCE_DEFAULT)
        news.setShowBadge(true)
        context.getSystemService<NotificationManager>()!!.createNotificationChannels(listOf(channel, news))
    }

    /** A new version is there. A tap opens the app and installs it. */
    fun update(context: Context, version: String) {
        if (silent(context)) return
        val w = words()
        val go = PendingIntent.getActivity(
            context, 4, Intent(context, MainActivity::class.java).setAction(UPDATE).addFlags(Intent.FLAG_ACTIVITY_SINGLE_TOP),
            PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE,
        )
        val notice = NotificationCompat.Builder(context, NEWS)
            .setSmallIcon(R.drawable.ic_leaf)
            .setColor(0xFF0C7C74.toInt())
            .setContentTitle(w.updateReady(w.release(version)))
            .setContentText(w.updateImportant)
            .setSilent(Calendar.getInstance().get(Calendar.HOUR_OF_DAY) !in 9..21) // it comes back every two hours
            .setContentIntent(go)
            .setAutoCancel(true)
            .addAction(0, w.updateNow, go)
            .build()
        context.getSystemService<NotificationManager>()!!.notify(NEWS_ID, notice)
    }

    fun updated(context: Context) = context.getSystemService<NotificationManager>()!!.cancel(NEWS_ID)

    private fun silent(context: Context) =
        Build.VERSION.SDK_INT >= 33 && ContextCompat.checkSelfPermission(context, Manifest.permission.POST_NOTIFICATIONS) != PackageManager.PERMISSION_GRANTED

    fun open(context: Context): PendingIntent = PendingIntent.getActivity(
        context, 0, Intent(context, MainActivity::class.java).addFlags(Intent.FLAG_ACTIVITY_SINGLE_TOP),
        PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE,
    )

    fun build(context: Context, status: Status): Notification {
        val w = words()
        val stop = PendingIntent.getService(
            context, 1, Intent(context, MapleVpnService::class.java).setAction(MapleVpnService.STOP),
            PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE,
        )
        shown = key(status)
        return NotificationCompat.Builder(context, CHANNEL)
            .setSmallIcon(R.drawable.ic_leaf)
            .setColor(0xFF0C7C74.toInt())
            .setContentTitle(w.title(status))
            .setContentText(if (status.phase == Phase.On && status.text) w.textMode else if (status.face == Phase.On) w.using(status.kind, Subscription.siteName(status.site)) else null)
            .setContentIntent(open(context))
            .setOngoing(true)
            .setShowWhen(false)
            .setSilent(true)
            .setOnlyAlertOnce(true)
            .setCategory(NotificationCompat.CATEGORY_SERVICE)
            .setForegroundServiceBehavior(NotificationCompat.FOREGROUND_SERVICE_IMMEDIATE)
            .addAction(0, w.disconnect, stop)
            .build()
    }

    fun show(context: Context, status: Status) {
        if (key(status) == shown || status.phase == Phase.Off) return
        if (silent(context)) return
        context.getSystemService<NotificationManager>()!!.notify(ID, build(context, status))
    }

    private fun key(status: Status) = "${status.face} ${status.text} ${status.site} ${status.kind} ${status.offline} ${Store.language}"
}
