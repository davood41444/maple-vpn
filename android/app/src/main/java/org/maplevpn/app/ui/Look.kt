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
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import org.maplevpn.app.English
import org.maplevpn.app.Phase
import org.maplevpn.app.R
import org.maplevpn.app.Words

/** The whole screen takes the colour of the connection: paper = off, amber = looking for a path, lake green = connected. */
@Immutable
data class Mood(
    val ground: Color,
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

    /** Something went wrong, on a paper page. */
    val alert get() = if (darkIcons) Color(0xFFB5432F) else Color(0xFFE08A78)
}

private val Paper = Mood(Color(0xFFE9EDEE), Color(0xFFD9E0E2), Color(0xFFB5432F), Color(0xFFCF7360), Color.White, Color(0xFF172124), Color(0xFF56656A), true)
private val Amber = Mood(Color(0xFFF2B33D), Color(0xFFE2A12A), Color(0xFFDB9720), Color(0xFFEBAF45), Color(0xFFFFF4D6), Color(0xFF2B1D03), Color(0xFF573F0C), true)
private val Lake = Mood(Color(0xFF0C7C74), Color(0xFF0A6A63), Color(0xFF1B9389), Color(0xFF43ABA2), Color(0xFFFFD98A), Color.White, Color(0xFFCDEBE7), false)
private val PaperNight = Mood(Color(0xFF172124), Color(0xFF243237), Color(0xFFA8402E), Color(0xFFC4695A), Color.White, Color(0xFFE9EDEE), Color(0xFF9FAEB3), false)
private val AmberNight = Mood(Color(0xFF2E2108), Color(0xFF43310E), Color(0xFF8F6414), Color(0xFFB9862A), Color(0xFFFFE3A3), Color(0xFFFFF1D2), Color(0xFFD3B878), false)
private val LakeNight = Mood(Color(0xFF0A2F2C), Color(0xFF11403C), Color(0xFF125A54), Color(0xFF2C7F77), Color(0xFFFFD98A), Color(0xFFECF7F5), Color(0xFF9CC7C1), false)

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
    fun Color.eased(): Color = animateColorAsState(this, tween(650), label = "mood").value
    return Mood(to.ground.eased(), to.plate.eased(), to.leaf.eased(), to.vein.eased(), to.live.eased(), to.text.eased(), to.soft.eased(), to.darkIcons)
}

val LocalWords = staticCompositionLocalOf<Words> { English }

private val Vazirmatn = FontFamily(
    Font(R.font.vazirmatn_regular, FontWeight.Normal),
    Font(R.font.vazirmatn_medium, FontWeight.Medium),
    Font(R.font.vazirmatn_bold, FontWeight.Bold),
    Font(R.font.vazirmatn_black, FontWeight.Black),
)

/** One family for both scripts; the weight does the work. */
object Type {
    val state = TextStyle(fontFamily = Vazirmatn, fontWeight = FontWeight.Black, fontSize = 38.sp, lineHeight = 50.sp)
    val title = TextStyle(fontFamily = Vazirmatn, fontWeight = FontWeight.Black, fontSize = 27.sp, lineHeight = 38.sp)
    val figure = TextStyle(fontFamily = Vazirmatn, fontWeight = FontWeight.Bold, fontSize = 17.sp, lineHeight = 26.sp)
    val body = TextStyle(fontFamily = Vazirmatn, fontWeight = FontWeight.Normal, fontSize = 16.sp, lineHeight = 26.sp)
    val strong = TextStyle(fontFamily = Vazirmatn, fontWeight = FontWeight.Medium, fontSize = 16.sp, lineHeight = 26.sp)
    val small = TextStyle(fontFamily = Vazirmatn, fontWeight = FontWeight.Normal, fontSize = 13.sp, lineHeight = 21.sp)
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
