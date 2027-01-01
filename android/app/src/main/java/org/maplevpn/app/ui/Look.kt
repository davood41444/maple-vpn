package org.maplevpn.app.ui

import androidx.compose.animation.animateColorAsState
import androidx.compose.animation.core.tween
import androidx.compose.foundation.isSystemInDarkTheme
import androidx.compose.runtime.Composable
import androidx.compose.runtime.Immutable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.staticCompositionLocalOf
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.PathFillType
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.graphics.StrokeCap
import androidx.compose.ui.graphics.StrokeJoin
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.graphics.vector.addPathNodes
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.Font
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import org.maplevpn.app.Phase
import org.maplevpn.app.R
import org.maplevpn.app.Words

/** The whole screen takes the colour of the connection: paper = off, amber = looking for a path, lake green = connected. */
@Immutable
data class Mood(
    val ground: Color,
    /** The ground gets deeper towards the bottom of the screen. */
    val deep: Color,
    val plate: Color,
    val leaf: Color,
    val vein: Color,
    val live: Color,
    val text: Color,
    val soft: Color,
    val darkIcons: Boolean,
) {
    /** Marks the path in use on a paper page. */
    val used get() = if (darkIcons) Teal else Color(0xFF35B5A8)

    /** Behind a choice that lies on a plate. */
    val sunk get() = text.copy(alpha = .07f)

    /** Something went wrong, on a paper page. */
    val alert get() = if (darkIcons) Color(0xFFB5432F) else Color(0xFFE08A78)
}

private fun mood(ground: Long, deep: Long, plate: Long, leaf: Long, vein: Long, live: Long, text: Long, soft: Long, darkIcons: Boolean) =
    Mood(Color(ground), Color(deep), Color(plate), Color(leaf), Color(vein), Color(live), Color(text), Color(soft), darkIcons)

private val Paper = mood(0xFFF1F5F5, 0xFFDCE5E6, 0xFFFFFFFF, 0xFFBE4430, 0xFFDB8070, 0xFFFFFFFF, 0xFF14201F, 0xFF52625F, true)
private val Amber = mood(0xFFF9C65C, 0xFFEB9F25, 0x4DFFFFFF, 0xFFC98210, 0xFFE5A83C, 0xFFFFF8E2, 0xFF2B1D03, 0xFF523B09, true)
private val Lake = mood(0xFF108A80, 0xFF064F4B, 0x24FFFFFF, 0xFF2BA99D, 0xFF66C6BC, 0xFFFFD98A, 0xFFFFFFFF, 0xFFCDEBE7, false)
private val PaperNight = mood(0xFF19262A, 0xFF0E1618, 0xFF243439, 0xFFB04430, 0xFFCC7362, 0xFFFFFFFF, 0xFFEAF0F0, 0xFF9FB0B3, false)
private val AmberNight = mood(0xFF46320B, 0xFF1F1603, 0x1FFFFFFF, 0xFF9C6E17, 0xFFC5923A, 0xFFFFE3A3, 0xFFFFF1D2, 0xFFD8BE82, false)
private val LakeNight = mood(0xFF0C4540, 0xFF051E1C, 0x1AFFFFFF, 0xFF17726A, 0xFF3D9289, 0xFFFFD98A, 0xFFECF7F5, 0xFFA2CCC6, false)

val Teal = Color(0xFF0C7C74)

@Composable
fun paper(): Mood = if (isSystemInDarkTheme()) PaperNight else Paper

@Composable
fun moodOf(phase: Phase): Mood {
    val night = isSystemInDarkTheme()
    val to = when (phase) {
        Phase.Off -> if (night) PaperNight else Paper
        Phase.On -> if (night) LakeNight else Lake
        else -> if (night) AmberNight else Amber
    }

    @Composable
    fun Color.eased(): Color = animateColorAsState(this, tween(350), label = "mood").value
    return Mood(to.ground.eased(), to.deep.eased(), to.plate.eased(), to.leaf.eased(), to.vein.eased(), to.live.eased(), to.text.eased(), to.soft.eased(), to.darkIcons)
}

val LocalWords = staticCompositionLocalOf<Words> { error("no words") }

private val Vazirmatn = FontFamily(
    Font(R.font.vazirmatn_regular, FontWeight.Normal),
    Font(R.font.vazirmatn_medium, FontWeight.Medium),
    Font(R.font.vazirmatn_bold, FontWeight.Bold),
    Font(R.font.vazirmatn_black, FontWeight.Black),
)

/** Vazirmatn has the Persian and the Latin letters. Russian and Chinese look better in the phone's own font than half in each. */
object Type {
    private class Styles(family: FontFamily) {
        val state = TextStyle(fontFamily = family, fontWeight = FontWeight.Black, fontSize = 32.sp, lineHeight = 42.sp)
        val title = TextStyle(fontFamily = family, fontWeight = FontWeight.Black, fontSize = 26.sp, lineHeight = 36.sp)
        val figure = TextStyle(fontFamily = family, fontWeight = FontWeight.Bold, fontSize = 17.sp, lineHeight = 26.sp)
        val body = TextStyle(fontFamily = family, fontWeight = FontWeight.Normal, fontSize = 16.sp, lineHeight = 26.sp)
        val strong = TextStyle(fontFamily = family, fontWeight = FontWeight.Medium, fontSize = 16.sp, lineHeight = 26.sp)
        val small = TextStyle(fontFamily = family, fontWeight = FontWeight.Normal, fontSize = 13.sp, lineHeight = 21.sp)
        val label = TextStyle(fontFamily = family, fontWeight = FontWeight.Medium, fontSize = 12.5.sp, lineHeight = 17.sp, textAlign = TextAlign.Center)
    }

    private val own = Styles(Vazirmatn)
    private val phone = Styles(FontFamily.Default)
    private var now = own

    fun suit(language: String) {
        now = if (language == "ru" || language == "zh") phone else own
    }

    val state get() = now.state
    val title get() = now.title
    val figure get() = now.figure
    val body get() = now.body
    val strong get() = now.strong
    val small get() = now.small
    val label get() = now.label
}

/** Drawn with the round lines of the leaf's veins. */
object Lines {
    private fun icon(name: String, vararg data: String, mirror: Boolean = false) =
        ImageVector.Builder(name, 24.dp, 24.dp, 24f, 24f, autoMirror = mirror).apply {
            for (d in data) {
                addPath(
                    addPathNodes(d), PathFillType.NonZero, stroke = SolidColor(Color.Black), strokeLineWidth = 2f,
                    strokeLineCap = StrokeCap.Round, strokeLineJoin = StrokeJoin.Round,
                )
            }
        }.build()

    val settings = icon(
        "settings", "M4,7.5 L12,7.5 M18.5,7.5 L20,7.5 M4,16.5 L5.5,16.5 M12,16.5 L20,16.5",
        "M15.2,4.7 A2.8,2.8 0,1 1,15.19 4.7 Z", "M8.8,13.7 A2.8,2.8 0,1 1,8.79 13.7 Z",
    )
    val back = icon("back", "M19,12 L5,12 M11,6 L5,12 L11,18", mirror = true)
    val open = icon("open", "M9.5,6 L15.5,12 L9.5,18", mirror = true)
    val power = icon("power", "M12,3.5 L12,11.5", "M7.4,6.4 A8,8 0,1 0,16.6 6.4")
    val paths = icon("paths", "M12,20.5 L12,4 M12,17 Q8,14 4.5,8 M12,17 Q16,14 19.5,8")
    val report = icon("report", "M5.5,20.5 L5.5,4 L18.5,4 L15.5,8.5 L18.5,13 L5.5,13")
    val message = icon("message", "M6,5 L18,5 Q20,5 20,7 L20,14 Q20,16 18,16 L11.5,16 L7,19.5 L7,16 L6,16 Q4,16 4,14 L4,7 Q4,5 6,5 Z", "M8.5,10.5 L15.5,10.5")
    val plane = icon("plane", "M20,4.5 L3.8,11 L9.5,13.5 L12,19.5 Z", "M9.5,13.5 L20,4.5")
    val check = icon("check", "M5,12.5 L10,17.5 L19,7")
    val add = icon("add", "M12,5 L12,19 M5,12 L19,12")
    val remove = icon("remove", "M5,7 L19,7 M9.5,7 L9.5,4.5 L14.5,4.5 L14.5,7 M7,7 L7.8,19.5 L16.2,19.5 L17,7")
    val scan = icon(
        "scan", "M4.5,4.5 L9.5,4.5 L9.5,9.5 L4.5,9.5 Z", "M14.5,4.5 L19.5,4.5 L19.5,9.5 L14.5,9.5 Z", "M4.5,14.5 L9.5,14.5 L9.5,19.5 L4.5,19.5 Z",
        "M14.5,14.5 L14.5,16.5 M19.5,14.5 L19.5,19.5 L16.5,19.5",
    )
    val picture = icon("picture", "M6,4.5 L18,4.5 Q20,4.5 20,6.5 L20,17.5 Q20,19.5 18,19.5 L6,19.5 Q4,19.5 4,17.5 L4,6.5 Q4,4.5 6,4.5 Z", "M4.5,16.5 L9,11.5 L12.5,15 L15,12.5 L19.5,17", "M15.5,8.5 L15.6,8.5")
    val paste = icon("paste", "M9,3.8 L15,3.8 L15,7 L9,7 Z", "M9,5.4 L6,5.4 L6,20.2 L18,20.2 L18,5.4 L15,5.4")
}
