package org.maplevpn.app

import android.content.Context
import android.graphics.Bitmap
import android.graphics.BitmapFactory
import android.graphics.Canvas
import android.graphics.Color
import android.net.Uri
import vpn.maple.mobile.Mobile

object Pictures {
    /** The link in the QR code of a picture from the gallery or from another app. Fails with a code for [Words.problem]. */
    fun link(context: Context, picture: Uri): String {
        val result = runCatching {
            val (pixels, width, height) = grey(context, picture)
            Mobile.scan(pixels, width, height, width, true)
        }
        return result.getOrElse { throw Exception(if (it.message == "bad link") "badcode" else "code", it) }
    }

    private fun grey(context: Context, picture: Uri): Triple<ByteArray, Int, Int> {
        fun read(options: BitmapFactory.Options) = context.contentResolver.openInputStream(picture).use { BitmapFactory.decodeStream(it, null, options) }
        val size = BitmapFactory.Options().apply { inJustDecodeBounds = true }
        read(size)
        var smaller = 1
        while (maxOf(size.outWidth, size.outHeight) / smaller > 2400) smaller *= 2
        val image = checkNotNull(read(BitmapFactory.Options().apply { inSampleSize = smaller }))
        // some codes are black on nothing, and nothing would be black too
        val page = Bitmap.createBitmap(image.width, image.height, Bitmap.Config.ARGB_8888)
        Canvas(page).run {
            drawColor(Color.WHITE)
            drawBitmap(image, 0f, 0f, null)
        }
        image.recycle()
        val line = IntArray(page.width)
        val out = ByteArray(page.width * page.height)
        for (y in 0 until page.height) {
            page.getPixels(line, 0, page.width, 0, y, page.width, 1)
            for (x in line.indices) {
                val c = line[x]
                out[y * page.width + x] = ((Color.red(c) * 77 + Color.green(c) * 150 + Color.blue(c) * 29) shr 8).toByte()
            }
        }
        return Triple(out, page.width, page.height)
    }
}
