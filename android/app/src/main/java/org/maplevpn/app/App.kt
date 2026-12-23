package org.maplevpn.app

import android.app.Application
import android.os.Build
import go.Seq
import vpn.maple.mobile.Mobile
import java.io.File

class App : Application() {
    override fun onCreate() {
        super.onCreate()
        self = this
        Store.open(this)
        Seq.setContext(this)
        val model = "${Build.MANUFACTURER} ${Build.MODEL}".replace(Regex("[^\\w .,-]"), " ")
        Mobile.setup(File(filesDir, "engine").path, "Android ${Build.VERSION.RELEASE}, $model".take(78))
        Notice.channel(this)
        Subscription.load()
    }

    companion object {
        lateinit var self: App
            private set
    }
}
