package org.maplevpn.app.ui

import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.animation.core.tween
import androidx.compose.foundation.isSystemInDarkTheme
import androidx.compose.foundation.layout.Spacer
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.drawWithCache
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.Path
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.layout.LayoutCoordinates
import kotlin.math.PI
import kotlin.math.min
import kotlin.math.sin

/** Where the leaf is on the page: the flag lies behind it. */
class Spot {
    private var page: LayoutCoordinates? = null
    private var leaf: LayoutCoordinates? = null
    var middle by mutableStateOf(Offset.Unspecified)
        private set

    fun page(c: LayoutCoordinates) { page = c; look() }
    fun leaf(c: LayoutCoordinates) { leaf = c; look() }

    private fun look() {
        val p = page?.takeIf { it.isAttached } ?: return
        val l = leaf?.takeIf { it.isAttached } ?: return
        middle = p.localBoundingBoxOf(l, clipBounds = false).center
    }
}

/**
 * The flag of the country that the connection goes through, faded into the green around the leaf. The leaf itself is the
 * one of the Canadian flag. Three shapes with a gradient, drawn once: no picture, and nothing that keeps moving.
 */
@Composable
fun Flag(site: String?, spot: Spot, modifier: Modifier = Modifier) {
    val known = site?.takeIf { it == "de" || it == "ca" }
    var last by remember { mutableStateOf(known) } // it stays while it fades out
    if (known != null && known != last) last = known
    val shown by animateFloatAsState(if (known != null) 1f else 0f, tween(if (known != null) 700 else 300), label = "flag")
    val night = isSystemInDarkTheme()
    val flag = last ?: return
    Spacer(
        modifier.graphicsLayer { alpha = shown }.drawWithCache {
            val middle = spot.middle
            if (middle == Offset.Unspecified) return@drawWithCache onDrawBehind {}
            val wide = size.width > size.height
            val high = if (wide) size.height * .92f else min(size.width * .86f, size.height * .5f)
            val top = middle.y - high / 2
            val strength = if (night) .72f else 1f
            fun faded(color: Color, alpha: Float): Brush {
                val full = color.copy(alpha = alpha * strength)
                val none = color.copy(alpha = 0f)
                return if (wide) {
                    Brush.radialGradient(0f to full, .45f to full, 1f to none, center = middle, radius = high * .72f)
                } else {
                    Brush.verticalGradient(0f to none, .3f to full, .7f to full, 1f to none, startY = top, endY = top + high)
                }
            }

            val parts = if (flag == "de") {
                // the stripes wave a little
                fun line(part: Float) = List(25) { i ->
                    val x = size.width * i / 24
                    Offset(x, top + high * part - .03f * high * sin(2 * PI.toFloat() * 1.05f * i / 24 + .4f))
                }
                fun stripe(from: Float, to: Float) = Path().apply {
                    line(from).forEachIndexed { i, p -> if (i == 0) moveTo(p.x, p.y) else lineTo(p.x, p.y) }
                    line(to).asReversed().forEach { lineTo(it.x, it.y) }
                    close()
                }
                listOf(
                    stripe(-.1f, 1 / 3f) to faded(Color(0xFF111111), .6f),
                    stripe(1 / 3f, 2 / 3f) to faded(Color(0xFFDD0000), .62f),
                    stripe(2 / 3f, 1.1f) to faded(Color(0xFFFFC400), .74f),
                )
            } else {
                val half = if (wide) high * .3f else size.width * .27f
                fun edge(x: Float) = List(17) { i -> Offset(x + .012f * high * sin(5f * i / 16), size.height * i / 16) }
                fun bar(from: Float, to: Float) = Path().apply {
                    edge(from).forEachIndexed { i, p -> if (i == 0) moveTo(p.x, p.y) else lineTo(p.x, p.y) }
                    edge(to).asReversed().forEach { lineTo(it.x, it.y) }
                    close()
                }
                val far = size.width * 1.1f
                val red = faded(Color(0xFFD80621), .64f)
                listOf(
                    bar(middle.x - far, middle.x - half) to red,
                    bar(middle.x - half, middle.x + half) to faded(Color.White, .26f),
                    bar(middle.x + half, middle.x + far) to red,
                )
            }
            onDrawBehind { for ((shape, brush) in parts) drawPath(shape, brush) }
        },
    )
}
