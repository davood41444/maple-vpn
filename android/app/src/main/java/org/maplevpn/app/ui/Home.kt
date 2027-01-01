package org.maplevpn.app.ui

import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.animation.core.tween
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.safeDrawingPadding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.BasicText
import androidx.compose.foundation.text.TextAutoSize
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.Icon
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.clipToBounds
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.lerp
import androidx.compose.ui.layout.onGloballyPositioned
import androidx.compose.ui.layout.onSizeChanged
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.coerceAtLeast
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import org.maplevpn.app.BuildConfig
import org.maplevpn.app.Phase
import org.maplevpn.app.Status
import org.maplevpn.app.Store
import org.maplevpn.app.Subscription
import org.maplevpn.app.Updates
import org.maplevpn.app.Vpn

/** What the row of buttons at the bottom does. Null = this user does not have it. */
class Doors(val paths: () -> Unit, val text: (() -> Unit)?, val telegram: (() -> Unit)?, val report: () -> Unit)

@Composable
fun Home(
    status: Status, problem: String, strip: @Composable (Mood) -> Unit,
    onToggle: () -> Unit, doors: Doors, onSettings: () -> Unit, onUpdate: () -> Unit,
) {
    val w = LocalWords.current
    val mood = moodOf(status.face)
    val rate = rates(status)
    val spot = remember { Spot() }
    Box(Modifier.fillMaxSize().ground(mood).clipToBounds()) {
        Flag(status.site.takeIf { status.face == Phase.On && !status.text }, spot, Modifier.fillMaxSize().onGloballyPositioned(spot::page))
    }
    BoxWithConstraints(Modifier.fillMaxSize().safeDrawingPadding()) {
        val wide = maxWidth > maxHeight && maxWidth > 560.dp
        val action = when (status.phase) {
            Phase.Off -> w.connect
            Phase.On -> w.disconnect
            else -> w.cancel
        }
        val leaf: @Composable (Modifier) -> Unit = { modifier ->
            Leaf(mood, status.face, status.paths, rate.down + rate.up > 1500, action, w.title(status), modifier.onGloballyPositioned(spot::leaf), onToggle)
        }
        if (wide) {
            Row(Modifier.fillMaxSize().padding(horizontal = 26.dp), Arrangement.spacedBy(28.dp)) {
                Column(Modifier.weight(1f).fillMaxHeight()) {
                    Box(Modifier.weight(1f).fillMaxWidth().padding(vertical = 14.dp), Alignment.Center) { leaf(Modifier.fillMaxHeight()) }
                    Power(action, status.phase, mood, onToggle)
                    Spacer(Modifier.height(18.dp))
                }
                Column(Modifier.weight(1.1f).fillMaxHeight()) {
                    Bar(mood, onSettings, onUpdate)
                    Column(Modifier.weight(1f).verticalScroll(rememberScrollState()), Arrangement.Center) {
                        strip(mood)
                        Words(status, problem, mood)
                        Figures(status, rate, mood)
                    }
                    Dock(status, mood, doors)
                }
            }
        } else {
            // without room for a large leaf, on a small phone or with large letters, the page scrolls
            // or a long message above it: the leaf must never lie on the message and its buttons
            var message by remember { mutableIntStateOf(0) }
            val longer = with(LocalDensity.current) { message.toDp() - 110.dp }.coerceAtLeast(0.dp)
            val short = maxHeight < (270 + 370 * LocalDensity.current.fontScale).dp + longer
            Column(
                Modifier.widthIn(max = 620.dp).align(Alignment.TopCenter).fillMaxSize().padding(horizontal = 20.dp)
                    .then(if (short) Modifier.verticalScroll(rememberScrollState()).heightIn(min = maxHeight) else Modifier),
            ) {
                Bar(mood, onSettings, onUpdate)
                Box(Modifier.onSizeChanged { message = it.height }) { strip(mood) }
                if (short) Spacer(Modifier.weight(1f))
                Box((if (short) Modifier.height(180.dp) else Modifier.weight(1f)).fillMaxWidth(), Alignment.Center) {
                    leaf(Modifier.widthIn(max = 330.dp).padding(vertical = 8.dp))
                }
                if (short) Spacer(Modifier.weight(1f))
                Words(status, problem, mood)
                Figures(status, rate, mood)
                Power(action, status.phase, mood, onToggle)
                Spacer(Modifier.height(12.dp))
                Dock(status, mood, doors)
            }
        }
    }
}

@Composable
private fun Bar(mood: Mood, onSettings: () -> Unit, onUpdate: () -> Unit) =
    Row(Modifier.fillMaxWidth().heightIn(min = 60.dp), Arrangement.SpaceBetween, Alignment.CenterVertically) {
        Row(verticalAlignment = Alignment.CenterVertically) {
            Say("Maple VPN", Type.figure, mood.text)
            Version(mood, onUpdate)
        }
        IconButton(Lines.settings, LocalWords.current.settings, mood.text, 11.dp, onSettings)
    }

/** The number of this version. A tap looks for a new one; when there is one, this is the button that installs it. */
@Composable
private fun Version(mood: Mood, onUpdate: () -> Unit) {
    val w = LocalWords.current
    val scope = rememberCoroutineScope()
    val offer by Updates.offer.collectAsState()
    val progress by Updates.progress.collectAsState()
    var answer by remember { mutableStateOf("") }
    val new = offer != null && progress < 0
    val text = when {
        new -> w.updateNow
        answer.isNotEmpty() -> answer
        else -> w.release(BuildConfig.VERSION_NAME)
    }
    Box(
        Modifier.padding(start = 4.dp).clip(RoundedCornerShape(50))
            .clickable(role = Role.Button, onClickLabel = if (new) w.updateNow else w.checkUpdate) {
                if (new) onUpdate()
                else if (answer.isEmpty() && progress < 0) scope.launch {
                    answer = "…"
                    val heard = withContext(Dispatchers.IO) { Updates.check(now = true) }
                    answer = if (!heard) w.noAnswer else if (Updates.offer.value == null) w.upToDate else ""
                    delay(3500)
                    answer = ""
                }
            }.heightIn(min = 44.dp),
        Alignment.Center,
    ) {
        Say(
            text, if (new) Type.small.copy(fontWeight = FontWeight.Bold) else Type.small, if (new) Color.White else mood.soft,
            (if (new) Modifier.clip(RoundedCornerShape(50)).background(Teal) else Modifier).padding(horizontal = if (new) 12.dp else 8.dp, vertical = 5.dp), lines = 1,
        )
    }
}

/** After half a minute without a path the app says so, instead of promising forever. */
@Composable
fun isStuck(status: Status): Boolean {
    var stuck by remember { mutableStateOf(false) }
    val looking = status.phase == Phase.Starting || status.phase == Phase.Searching
    LaunchedEffect(looking, status.offline, status.text) {
        stuck = false
        if (looking && !status.offline) {
            delay(30_000)
            stuck = true
        }
    }
    return stuck
}

@Composable
private fun Words(status: Status, problem: String, mood: Mood) {
    val w = LocalWords.current
    val stuck = isStuck(status)
    val account by Subscription.account.collectAsState()
    val connected = status.face == Phase.On && !status.text
    val hint = when {
        status.phase == Phase.Off -> if (problem.isEmpty()) w.offHint else w.problem(problem)
        status.phase == Phase.On && status.text -> w.textMode
        connected -> listOfNotNull(
            if (status.ping > 0) w.ping(status.ping) else null,
            if (Store.pin == "path:" + status.path.substringBefore('~')) w.byHand else null,
        ).joinToString(" · ")
        status.offline -> w.offlineHint
        status.phase == Phase.On -> w.movingHint
        problem in Vpn.refused -> w.problem(problem)
        status.text -> if (stuck) w.textStuck else w.textStarting
        stuck -> w.stuckHint
        status.phase == Phase.Starting -> w.startingHint
        else -> w.searchingHint
    }
    Column(Modifier.fillMaxWidth().semantics { liveRegion = LiveRegionMode.Polite }, horizontalAlignment = Alignment.CenterHorizontally) {
        Say(if (stuck) w.stuck else w.title(status), Type.state.copy(textAlign = TextAlign.Center), mood.text)
        if (connected) { // two lines as well, so that nothing jumps
            Say(w.using(status.kind, Subscription.siteName(status.site)), Type.strong.copy(textAlign = TextAlign.Center), mood.text, Modifier.padding(top = 2.dp))
            Say(hint, Type.body.copy(textAlign = TextAlign.Center), mood.soft, Modifier.heightIn(min = 26.dp))
        } else {
            Say(hint, Type.body.copy(textAlign = TextAlign.Center), mood.soft, Modifier.padding(top = 2.dp).heightIn(min = 52.dp))
        }
        // what the panel has counted, on all devices and both servers together
        account?.takeIf { !it.foreign && it.used > 0 }?.let { a ->
            Say(w.total(w.size(a.used), a.quota.takeIf { it > 0 }?.let(w::size)), Type.small.copy(textAlign = TextAlign.Center), mood.soft)
        }
    }
}

@Composable
private fun Figures(status: Status, rate: Rates, mood: Mood) {
    val w = LocalWords.current
    // the place stays reserved, so that nothing jumps when the connection is there
    if (status.phase != Phase.On) {
        Spacer(Modifier.height(if (status.phase == Phase.Off) 24.dp else 96.dp))
        return
    }
    Row(Modifier.fillMaxWidth().padding(top = 8.dp, bottom = 14.dp).clip(Plate).background(mood.plate).padding(horizontal = 18.dp, vertical = 12.dp), Arrangement.spacedBy(12.dp)) {
        Figure(w.download, w.speed(rate.down), mood, Modifier.weight(1.2f))
        Figure(w.upload, w.speed(rate.up), mood, Modifier.weight(1.2f))
        Figure(w.duration, w.time(status.time - status.started), mood, Modifier.weight(1f))
    }
}

@Composable
private fun Figure(label: String, value: String, mood: Mood, modifier: Modifier) = Column(modifier) {
    // smaller rather than cut off, on small phones with large letters
    BasicText(label, style = Type.small.copy(color = mood.soft), maxLines = 1, autoSize = TextAutoSize.StepBased(8.sp, Type.small.fontSize, .5.sp))
    BasicText(value, style = Type.figure.copy(color = mood.text), maxLines = 1, autoSize = TextAutoSize.StepBased(10.sp, Type.figure.fontSize, .5.sp))
}

/** Does the same as the leaf, for everybody who does not guess that the leaf is a button. */
@Composable
private fun Power(action: String, phase: Phase, mood: Mood, onToggle: () -> Unit) {
    // it only stands out when there is something to do
    val call by animateFloatAsState(if (phase == Phase.Off) 1f else 0f, tween(650), label = "call")
    Button(action, lerp(mood.plate, Teal, call), lerp(mood.text, Color.White, call), Modifier.fillMaxWidth().heightIn(min = 60.dp), Lines.power, onClick = onToggle)
}

/** Everything else is one tap away: the paths, the two ways for bad days, and help. */
@Composable
private fun Dock(status: Status, mood: Mood, doors: Doors) {
    val w = LocalWords.current
    Row(Modifier.fillMaxWidth().padding(bottom = 14.dp).clip(Plate).background(mood.plate).padding(6.dp), Arrangement.spacedBy(2.dp)) {
        Door(Lines.paths, w.paths, mood, false, Modifier.weight(1f), doors.paths)
        doors.text?.let { Door(Lines.message, w.textMode, mood, status.text, Modifier.weight(1f), it) }
        doors.telegram?.let { Door(Lines.plane, w.telegramOnlyMode, mood, false, Modifier.weight(1f), it) }
        Door(Lines.report, w.report, mood, false, Modifier.weight(1f), doors.report)
    }
}

@Composable
private fun Door(icon: ImageVector, name: String, mood: Mood, on: Boolean, modifier: Modifier, onClick: () -> Unit) = Column(
    modifier.clip(RoundedCornerShape(20.dp)).background(if (on) mood.text.copy(alpha = .14f) else Color.Transparent)
        .clickable(role = Role.Button, onClick = onClick).heightIn(min = 78.dp).padding(horizontal = 4.dp, vertical = 10.dp),
    Arrangement.spacedBy(6.dp), Alignment.CenterHorizontally,
) {
    Icon(icon, null, Modifier.size(23.dp), mood.text)
    BasicText(name, style = Type.label.copy(color = mood.text), maxLines = 2, autoSize = TextAutoSize.StepBased(9.sp, Type.label.fontSize, .5.sp))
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
