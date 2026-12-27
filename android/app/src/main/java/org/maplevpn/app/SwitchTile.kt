package org.maplevpn.app

import android.annotation.SuppressLint
import android.app.PendingIntent
import android.content.ComponentName
import android.content.Context
import android.content.Intent
import android.os.Build
import android.service.quicksettings.Tile
import android.service.quicksettings.TileService

/** The switch in the quick settings of the phone. */
class SwitchTile : TileService() {
    override fun onStartListening() {
        val tile = qsTile ?: return
        val status = Vpn.refresh()
        tile.state = if (status.phase == Phase.Off) Tile.STATE_INACTIVE else Tile.STATE_ACTIVE
        tile.label = getString(R.string.app_name)
        if (Build.VERSION.SDK_INT >= 29) {
            tile.subtitle = if (status.phase == Phase.On && !status.text) Subscription.siteName(status.site) else words().title(status)
        }
        tile.updateTile()
    }

    override fun onTileAdded() = update(this)

    override fun onClick() {
        when {
            Vpn.status.value.phase != Phase.Off -> Vpn.stop(this)
            Vpn.ready(this) -> runCatching { Vpn.start(this) }.onFailure { openApp() }
            else -> openApp()
        }
    }

    @SuppressLint("StartActivityAndCollapseDeprecated")
    private fun openApp() {
        val intent = Intent(this, MainActivity::class.java).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
        if (Build.VERSION.SDK_INT >= 34) {
            startActivityAndCollapse(PendingIntent.getActivity(this, 2, intent, PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE))
        } else {
            @Suppress("DEPRECATION")
            startActivityAndCollapse(intent)
        }
    }

    companion object {
        fun update(context: Context) {
            runCatching { requestListeningState(context, ComponentName(context, SwitchTile::class.java)) }
        }
    }
}
