package org.maplevpn.app.ui

import androidx.compose.animation.core.LinearEasing
import androidx.compose.animation.core.RepeatMode
import androidx.compose.animation.core.Spring
import androidx.compose.animation.core.animateFloat
import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.animation.core.infiniteRepeatable
import androidx.compose.animation.core.rememberInfiniteTransition
import androidx.compose.animation.core.spring
import androidx.compose.animation.core.tween
import androidx.compose.foundation.Canvas
import androidx.compose.foundation.clickable
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.interaction.collectIsFocusedAsState
import androidx.compose.foundation.interaction.collectIsPressedAsState
import androidx.compose.foundation.layout.aspectRatio
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableFloatStateOf
import androidx.compose.runtime.remember
import androidx.compose.ui.Modifier
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.Path
import androidx.compose.ui.graphics.PathMeasure
import androidx.compose.ui.graphics.StrokeCap
import androidx.compose.ui.graphics.drawscope.DrawScope
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.graphics.drawscope.withTransform
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.graphics.vector.PathParser
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.semantics.stateDescription
import org.maplevpn.app.PathInfo
import org.maplevpn.app.Phase
import kotlin.math.abs

private class Shape {
    private fun parse(d: String) = PathParser().parsePathString(d).toPath()
    val body = parse(LeafShape.BODY)
    val veins = LeafShape.VEINS.map(::parse)
    val stem = parse(LeafShape.STEM)
    val measures = veins.map { PathMeasure().apply { setPath(it, false) } }
    val stemMeasure = PathMeasure().apply { setPath(stem, false) }
}

/**
 * The connect button. Its seven veins are the seven paths out of the country: they light up in turn while the app looks
 * for one, the chosen vein turns gold, and light runs down it whenever data really flows.
 */
@Composable
fun Leaf(
    mood: Mood, phase: Phase, paths: List<PathInfo>, busy: Boolean, action: String, state: String,
    modifier: Modifier = Modifier, onClick: (() -> Unit)?,
) {
    val shape = remember { Shape() }
    val touch = remember { MutableInteractionSource() }
    val pressed by touch.collectIsPressedAsState()
    val focused by touch.collectIsFocusedAsState()
    val size by animateFloatAsState(if (pressed) .965f else 1f, spring(Spring.DampingRatioMediumBouncy, Spring.StiffnessMediumLow), label = "press")
    val families = paths.groupBy { it.family }.values.toList()
    val active = families.indexOfFirst { f -> f.any { it.active } }.takeIf { it >= 0 && phase == Phase.On }?.rem(shape.veins.size)
    val grown by animateFloatAsState(if (active != null) 1f else 0f, tween(if (active != null) 800 else 250), label = "grown")
    val looking = phase == Phase.Starting || phase == Phase.Searching
    val still = remember { mutableFloatStateOf(0f) }
    val sweep = if (looking) {
        rememberInfiniteTransition("sweep").animateFloat(0f, shape.veins.size.toFloat(), infiniteRepeatable(tween(1900, easing = LinearEasing)), "sweep")
    } else {
        still
    }
    val run = if (active != null && busy) {
        rememberInfiniteTransition("run").animateFloat(0f, 1f, infiniteRepeatable(tween(1150, easing = LinearEasing), RepeatMode.Restart), "run")
    } else {
        still
    }

    Canvas(
        modifier
            .aspectRatio(1f)
            .graphicsLayer { scaleX = size; scaleY = size }
            .then(
                if (onClick == null) Modifier else Modifier
                    .clickable(touch, indication = null, onClickLabel = action, role = Role.Button, onClick = onClick)
                    .semantics { contentDescription = "Maple VPN"; stateDescription = state },
            ),
    ) {
        val k = this.size.minDimension / LeafShape.BOX
        val middle = Offset(this.size.width / 2, this.size.height / 2)
        drawCircle(mood.plate, 100f * k, middle, alpha = .45f)
        drawCircle(mood.plate, 84f * k, middle, alpha = .55f)
        if (focused) drawCircle(mood.soft, 99f * k, middle, style = Stroke(1.5f * k))
        withTransform({ scale(k * LEAF, k * LEAF, Offset.Zero); translate(OUT, OUT - 3f) }) {
            drawPath(shape.body, mood.leaf)
            shape.veins.forEachIndexed { i, vein ->
                val family = families.getOrNull(i)
                val dead = phase == Phase.On && family != null && family.none { it.alive }
                line(vein, mood.vein.copy(alpha = if (dead) .4f else 1f), 2.6f)
                if (looking) {
                    val at = sweepOrder.indexOf(i)
                    val gap = abs(sweep.value - at).let { minOf(it, shape.veins.size - it) }
                    if (gap < 1.3f) line(vein, mood.live.copy(alpha = 1f - gap / 1.3f), 4.4f)
                }
            }
            line(shape.stem, mood.vein, 2.6f)
            if (active != null && grown > 0f) {
                val vein = shape.measures[active]
                line(piece(shape.stemMeasure, 0f, 1f), mood.live.copy(alpha = grown), 4.8f)
                line(piece(vein, 0f, grown), mood.live, 4.8f)
                if (busy && grown == 1f) light(shape, active, run.value)
            }
        }
    }
}

/** The part of the disc that the leaf takes, and what moves it to the middle. */
private const val LEAF = .72f
private const val OUT = 100f / LEAF - 100f

/** From the left edge of the leaf to the right one, so that the search walks around it. */
private val sweepOrder = listOf(6, 4, 2, 0, 1, 3, 5)

private fun piece(measure: PathMeasure, from: Float, to: Float) = Path().also { measure.getSegment(measure.length * from, measure.length * to, it, true) }

private fun DrawScope.line(path: Path, color: Color, width: Float) = drawPath(path, color, style = Stroke(width, cap = StrokeCap.Round))

/** A short light that travels from the tip of the vein down the stem: from the server to the phone. */
private fun DrawScope.light(shape: Shape, index: Int, progress: Float) {
    val vein = shape.measures[index]
    val stem = shape.stemMeasure
    val total = vein.length + stem.length
    val head = progress * (total + 26f)
    val tail = head - 26f
    val out = Path()
    if (tail < vein.length) vein.getSegment(vein.length - head.coerceAtMost(vein.length), vein.length - tail.coerceAtLeast(0f), out, true)
    if (head > vein.length) stem.getSegment((tail - vein.length).coerceAtLeast(0f), (head - vein.length).coerceAtMost(stem.length), out, true)
    line(out, Color.White, 4.8f)
}
