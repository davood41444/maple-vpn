package org.maplevpn.app.ui

import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.IntrinsicSize
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.safeDrawingPadding
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.text.BasicText
import androidx.compose.foundation.text.TextAutoSize
import androidx.compose.foundation.verticalScroll
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableLongStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import kotlinx.coroutines.delay
import org.maplevpn.app.Phase
import org.maplevpn.app.Status
import org.maplevpn.app.Subscription

@Composable
fun Home(
    status: Status, problem: String, strip: @Composable (Mood) -> Unit,
    onToggle: () -> Unit, onPaths: () -> Unit, onReport: () -> Unit, onSettings: () -> Unit,
) {
    val w = LocalWords.current
    val mood = moodOf(status.phase)
    val rate = rates(status)
    BoxWithConstraints(Modifier.fillMaxSize().background(mood.ground).safeDrawingPadding()) {
        val wide = maxWidth > maxHeight && maxWidth > 560.dp
        val leaf: @Composable (Modifier) -> Unit = { modifier ->
            Leaf(
                mood, status.phase, status.paths, rate.down + rate.up > 1500,
                if (status.phase == Phase.Off) w.connect else w.disconnect, w.title(status), modifier, onToggle,
            )
        }
        if (wide) {
            Row(Modifier.fillMaxSize().padding(horizontal = 26.dp), Arrangement.spacedBy(28.dp), Alignment.CenterVertically) {
                Box(Modifier.weight(1f).fillMaxHeight().padding(vertical = 14.dp), Alignment.Center) { leaf(Modifier.fillMaxHeight()) }
                Column(Modifier.weight(1.1f).fillMaxHeight()) {
                    Bar(mood, onSettings)
                    Column(Modifier.weight(1f).verticalScroll(rememberScrollState()), Arrangement.Center) {
                        strip(mood)
                        Words(status, problem, mood)
                        Figures(status, rate, mood)
                    }
                    Actions(mood, onPaths, onReport)
                }
            }
        } else {
            val short = maxHeight < 600.dp
            Column(
                Modifier.widthIn(max = 620.dp).align(Alignment.TopCenter).fillMaxSize().padding(horizontal = 26.dp)
                    .then(if (short) Modifier.verticalScroll(rememberScrollState()) else Modifier),
            ) {
                Bar(mood, onSettings)
                strip(mood)
                Box(if (short) Modifier.height(230.dp).fillMaxWidth() else Modifier.weight(1f).fillMaxWidth(), Alignment.Center) {
                    leaf(Modifier.widthIn(max = 400.dp).padding(vertical = 10.dp))
                }
                Words(status, problem, mood)
                Figures(status, rate, mood)
                Actions(mood, onPaths, onReport)
            }
        }
    }
}

@Composable
private fun Bar(mood: Mood, onSettings: () -> Unit) =
    Row(Modifier.fillMaxWidth().heightIn(min = 60.dp), Arrangement.SpaceBetween, Alignment.CenterVertically) {
        Say("Maple VPN", Type.figure, mood.text)
        IconButton(Lines.settings, LocalWords.current.settings, mood.text, 11.dp, onSettings)
    }

@Composable
private fun Words(status: Status, problem: String, mood: Mood) {
    val w = LocalWords.current
    // After half a minute without a path say so, instead of promising forever.
    var stuck by remember { mutableStateOf(false) }
    val looking = status.phase == Phase.Starting || status.phase == Phase.Searching
    LaunchedEffect(looking, status.offline) {
        stuck = false
        if (looking && !status.offline) {
            delay(30_000)
            stuck = true
        }
    }
    val hint = when {
        status.phase == Phase.Off -> if (problem.isEmpty()) w.offHint else w.problem(problem)
        status.phase == Phase.On -> w.through(Subscription.siteName(status.site)) + if (status.ping > 0) " · " + w.ping(status.ping) else ""
        status.offline -> w.offlineHint
        stuck -> w.stuckHint
        status.phase == Phase.Starting -> w.startingHint
        else -> w.searchingHint
    }
    Column(Modifier.semantics { liveRegion = LiveRegionMode.Polite }) {
        Say(if (stuck) w.stuck else w.title(status), Type.state, mood.text)
        Say(hint, Type.body, mood.soft, Modifier.heightIn(min = 52.dp))
    }
}

@Composable
private fun Figures(status: Status, rate: Rates, mood: Mood) {
    val w = LocalWords.current
    var now by remember { mutableLongStateOf(System.currentTimeMillis() / 1000) }
    LaunchedEffect(status) { now = System.currentTimeMillis() / 1000 }
    // the place stays reserved, so that nothing jumps when the connection is there
    Row(Modifier.fillMaxWidth().padding(top = 6.dp, bottom = 18.dp).heightIn(min = 50.dp), Arrangement.spacedBy(12.dp)) {
        if (status.phase != Phase.On) return@Row
        Figure(w.download, w.speed(rate.down), mood, Modifier.weight(1.2f))
        Figure(w.upload, w.speed(rate.up), mood, Modifier.weight(1.2f))
        Figure(w.duration, w.time(now - status.started), mood, Modifier.weight(1f))
    }
}

@Composable
private fun Figure(label: String, value: String, mood: Mood, modifier: Modifier) = Column(modifier) {
    Say(label, Type.small, mood.soft, lines = 1)
    // smaller rather than cut off, on small phones with large letters
    BasicText(value, style = Type.figure.copy(color = mood.text), maxLines = 1, autoSize = TextAutoSize.StepBased(10.sp, Type.figure.fontSize, .5.sp))
}

@Composable
private fun Actions(mood: Mood, onPaths: () -> Unit, onReport: () -> Unit) {
    val w = LocalWords.current
    Row(Modifier.fillMaxWidth().height(IntrinsicSize.Max), Arrangement.spacedBy(12.dp)) {
        Button(w.paths, mood.plate, mood.text, Modifier.weight(1f).fillMaxHeight(), Lines.paths, onClick = onPaths)
        Button(w.report, mood.plate, mood.text, Modifier.weight(1.4f).fillMaxHeight(), Lines.report, onClick = onReport)
    }
    Spacer(Modifier.height(18.dp))
}

data class Rates(val down: Long, val up: Long)

/** Bytes per second, smoothed over the last few readings. */
@Composable
private fun rates(status: Status): Rates {
    val last = remember { mutableStateOf(Triple(0L, 0L, 0L)) }
    var rate by remember { mutableStateOf(Rates(0, 0)) }
    LaunchedEffect(status) {
        val (time, down, up) = last.value
        val now = System.nanoTime() / 1_000_000
        if (status.phase != Phase.On) {
            rate = Rates(0, 0)
            last.value = Triple(0L, 0L, 0L)
        } else if (time == 0L || status.down < down || status.up < up) {
            last.value = Triple(now, status.down, status.up)
        } else if (now - time > 400) {
            fun mix(old: Long, bytes: Long) = (old * 4 + bytes * 1000 / (now - time) * 6) / 10
            rate = Rates(mix(rate.down, status.down - down), mix(rate.up, status.up - up))
            last.value = Triple(now, status.down, status.up)
        }
    }
    return rate
}
