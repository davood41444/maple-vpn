package org.maplevpn.app.ui

import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.RowScope
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.safeDrawingPadding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.selection.selectable
import androidx.compose.foundation.selection.selectableGroup
import androidx.compose.foundation.selection.toggleable
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.BasicText
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.Icon
import androidx.compose.material3.Switch
import androidx.compose.material3.SwitchDefaults
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.style.TextDirection
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.compose.foundation.text.TextAutoSize

@Composable
fun Say(text: String, style: TextStyle, color: Color, modifier: Modifier = Modifier, lines: Int = Int.MAX_VALUE) =
    BasicText(text, modifier, style.copy(color = color), overflow = TextOverflow.Ellipsis, maxLines = lines)

val Plate = RoundedCornerShape(26.dp)

fun Modifier.ground(mood: Mood) = background(Brush.verticalGradient(listOf(mood.ground, mood.deep)))

/** Lines that belong together, on one plate. */
@Composable
fun Card(mood: Mood, modifier: Modifier = Modifier, content: @Composable ColumnScope.() -> Unit) =
    Column(modifier.fillMaxWidth().padding(bottom = 12.dp).clip(Plate).background(mood.plate).padding(horizontal = 18.dp, vertical = 8.dp), content = content)

@Composable
fun Button(
    text: String, ground: Color, ink: Color, modifier: Modifier = Modifier, icon: ImageVector? = null, enabled: Boolean = true, onClick: () -> Unit,
) = Row(
    modifier
        .clip(Plate)
        .background(if (enabled) ground else ground.copy(alpha = .5f))
        .clickable(enabled = enabled, role = Role.Button, onClick = onClick)
        .heightIn(min = 52.dp)
        .padding(horizontal = 14.dp, vertical = 10.dp),
    horizontalArrangement = Arrangement.spacedBy(10.dp, Alignment.CenterHorizontally),
    verticalAlignment = Alignment.CenterVertically,
) {
    if (icon != null) Icon(icon, null, Modifier.size(21.dp), ink)
    Say(text, Type.strong, ink, lines = 2)
}

/** [shift] lines the picture up with the edge of the page; the touch area reaches over it. */
@Composable
fun IconButton(icon: ImageVector, label: String, color: Color, shift: Dp = 0.dp, onClick: () -> Unit) =
    Box(Modifier.offset(x = shift).size(48.dp).clip(CircleShape).clickable(role = Role.Button, onClick = onClick), Alignment.Center) {
        Icon(icon, label, Modifier.size(25.dp), color)
    }

/** One message on the main screen with what can be done about it. */
@Composable
fun Strip(text: String, mood: Mood, action: String?, onAction: () -> Unit, other: String? = null, onOther: () -> Unit = {}) =
    Column(Modifier.fillMaxWidth().clip(Plate).background(mood.plate).padding(start = 18.dp, end = 10.dp, top = 12.dp, bottom = 8.dp)) {
        Say(text, Type.body, mood.text, Modifier.padding(end = 8.dp))
        if (action != null || other != null) {
            Row(Modifier.fillMaxWidth(), Arrangement.End) {
                if (other != null) Link(other, mood.soft, onOther)
                if (action != null) Link(action, mood.text, onAction)
            }
        } else {
            Spacer(Modifier.height(4.dp))
        }
    }

@Composable
fun Link(text: String, color: Color, onClick: () -> Unit) = Box(
    Modifier.clip(RoundedCornerShape(12.dp)).clickable(role = Role.Button, onClick = onClick).heightIn(min = 44.dp).padding(horizontal = 14.dp),
    Alignment.Center,
) { Say(text, Type.strong, color) }

/** A page with a title and a way back. */
@Composable
fun Page(title: String, mood: Mood, onBack: (() -> Unit)?, scroll: Boolean = true, bottom: Dp = 28.dp, content: @Composable ColumnScope.() -> Unit) {
    val w = LocalWords.current
    Box(Modifier.fillMaxSize().ground(mood).safeDrawingPadding().imePadding(), Alignment.TopCenter) {
        Column(Modifier.widthIn(max = 620.dp).fillMaxSize().padding(horizontal = 18.dp)) {
            // the arrow lines up with the text below it, its touch area reaches over the edge
            Row(Modifier.fillMaxWidth().offset(x = if (onBack == null) 0.dp else (-13).dp).heightIn(min = 60.dp), verticalAlignment = Alignment.CenterVertically) {
                if (onBack != null) IconButton(Lines.back, w.back, mood.text, onClick = onBack)
                Say(title, Type.title, mood.text, Modifier.semantics { heading() })
            }
            Column(
                if (scroll) Modifier.fillMaxSize().verticalScroll(rememberScrollState()).padding(top = 6.dp, bottom = bottom) else Modifier.fillMaxSize().padding(top = 6.dp),
                content = content,
            )
        }
    }
}

/** A line of the settings. */
@Composable
fun Setting(title: String, hint: String?, mood: Mood, onClick: (() -> Unit)? = null, end: @Composable RowScope.() -> Unit = {}) = Row(
    Modifier
        .fillMaxWidth()
        .then(if (onClick != null) Modifier.clickable(role = Role.Button, onClick = onClick) else Modifier)
        .heightIn(min = 58.dp)
        .padding(vertical = 9.dp),
    Arrangement.spacedBy(16.dp),
    Alignment.CenterVertically,
) {
    Column(Modifier.weight(1f)) {
        Say(title, Type.strong, mood.text)
        if (hint != null) Say(hint, Type.small, mood.soft)
    }
    end()
}

@Composable
fun SwitchSetting(title: String, hint: String?, mood: Mood, checked: Boolean, onChange: (Boolean) -> Unit) = Row(
    Modifier.fillMaxWidth().toggleable(checked, role = Role.Switch, onValueChange = onChange).heightIn(min = 58.dp).padding(vertical = 9.dp),
    Arrangement.spacedBy(16.dp),
    Alignment.CenterVertically,
) {
    Column(Modifier.weight(1f)) {
        Say(title, Type.strong, mood.text)
        if (hint != null) Say(hint, Type.small, mood.soft)
    }
    Toggle(checked, mood)
}

@Composable
fun Toggle(checked: Boolean, mood: Mood) = Switch(
    checked, null,
    colors = SwitchDefaults.colors(
        checkedTrackColor = Teal, checkedThumbColor = Color.White, checkedBorderColor = Teal,
        uncheckedTrackColor = mood.plate, uncheckedThumbColor = mood.soft, uncheckedBorderColor = mood.soft,
    ),
)

/** A few choices side by side, one of them chosen. More than three go on several lines. */
@Composable
fun Choice(options: List<Pair<String, String>>, chosen: String, mood: Mood, modifier: Modifier = Modifier, onChoose: (String) -> Unit) = Column(
    modifier.fillMaxWidth().clip(Plate).background(mood.sunk).padding(4.dp).selectableGroup(),
    Arrangement.spacedBy(4.dp),
) {
    for (line in options.chunked(3)) Row(Modifier.fillMaxWidth(), Arrangement.spacedBy(4.dp)) {
        for ((key, text) in line) {
            val on = key == chosen
            Box(
                Modifier
                    .weight(1f)
                    .clip(RoundedCornerShape(22.dp))
                    .background(if (on) Teal else Color.Transparent)
                    .selectable(on, role = Role.RadioButton) { onChoose(key) }
                    .heightIn(min = 46.dp)
                    .padding(horizontal = 6.dp, vertical = 8.dp),
                Alignment.Center,
            ) { BasicText(text, style = Type.strong.copy(color = if (on) Color.White else mood.text), maxLines = 1, autoSize = TextAutoSize.StepBased(10.sp, Type.strong.fontSize, .5.sp)) }
        }
    }
}

@Composable
fun Field(value: String, hint: String, mood: Mood, onChange: (String) -> Unit, modifier: Modifier = Modifier, link: Boolean = false, options: KeyboardOptions = KeyboardOptions.Default) =
    BasicTextField(
        value, onChange,
        modifier.fillMaxWidth().clip(Plate).background(mood.plate).padding(horizontal = 18.dp, vertical = 16.dp),
        textStyle = Type.body.copy(color = mood.text, textDirection = if (link) TextDirection.Ltr else TextDirection.Content),
        cursorBrush = SolidColor(mood.text),
        keyboardOptions = options,
        minLines = 3, maxLines = 5,
        decorationBox = { inner ->
            Box {
                if (value.isEmpty()) Say(hint, Type.body.copy(textDirection = if (link) TextDirection.Ltr else TextDirection.Content), mood.soft)
                inner()
            }
        },
    )
