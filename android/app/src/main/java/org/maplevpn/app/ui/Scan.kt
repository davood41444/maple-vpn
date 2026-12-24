package org.maplevpn.app.ui

import android.Manifest
import android.content.Context
import android.content.Intent
import android.content.pm.PackageManager
import android.graphics.Bitmap
import android.graphics.Matrix
import android.graphics.Paint
import android.net.Uri
import android.provider.Settings
import android.util.Size
import androidx.activity.compose.LocalActivity
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts.RequestPermission
import androidx.camera.core.CameraSelector
import androidx.camera.core.ImageAnalysis
import androidx.camera.core.ImageProxy
import androidx.camera.core.resolutionselector.ResolutionSelector
import androidx.camera.core.resolutionselector.ResolutionStrategy
import androidx.camera.lifecycle.ProcessCameraProvider
import androidx.camera.lifecycle.awaitInstance
import androidx.compose.foundation.Canvas
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.Stable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.Path
import androidx.compose.ui.graphics.StrokeCap
import androidx.compose.ui.graphics.StrokeJoin
import androidx.compose.ui.graphics.drawscope.DrawScope
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.graphics.nativeCanvas
import androidx.compose.ui.graphics.toArgb
import androidx.compose.ui.hapticfeedback.HapticFeedbackType
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalHapticFeedback
import androidx.compose.ui.platform.LocalView
import androidx.compose.ui.unit.dp
import androidx.core.content.ContextCompat
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.LifecycleOwner
import androidx.lifecycle.compose.LocalLifecycleOwner
import androidx.lifecycle.repeatOnLifecycle
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.coroutineScope
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.filterNotNull
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import vpn.maple.mobile.Mobile
import java.nio.ByteBuffer
import java.util.concurrent.Executors
import kotlin.math.max
import kotlin.math.min

private val Night = Color(0xFF172124)
private val Light = Color(0xFFE9EDEE)
private val Gold = Color(0xFFFFD98A)

/** The camera looks for the QR code of a link. What it sees is shown in the colours of the app. */
@Composable
fun ScanPage(onBack: () -> Unit, onLink: (String) -> Unit) {
    val w = LocalWords.current
    val mood = paper()
    val context = LocalContext.current
    val activity = LocalActivity.current
    val view = LocalView.current
    val touch = LocalHapticFeedback.current
    val owner = LocalLifecycleOwner.current
    val eye = remember { Eye() }
    var allowed by remember { mutableStateOf(allowed(context)) }
    var refused by remember { mutableStateOf(false) }
    val ask = rememberLauncherForActivityResult(RequestPermission()) {
        allowed = it
        refused = !it
    }

    LaunchedEffect(Unit) {
        if (!allowed) ask.launch(Manifest.permission.CAMERA)
        owner.lifecycle.repeatOnLifecycle(Lifecycle.State.RESUMED) { allowed = allowed(context) } // back from the settings
    }
    LaunchedEffect(allowed) {
        if (!allowed) return@LaunchedEffect
        val link = eye.look(context, owner) { view.display?.rotation }
        if (link.isNotEmpty()) {
            touch.performHapticFeedback(HapticFeedbackType.LongPress)
            onLink(link)
        }
    }

    Page(w.scan, mood, onBack, scroll = false) {
        val text = when {
            eye.problem.isNotEmpty() -> w.problem(eye.problem)
            refused -> w.cameraNeeded
            else -> w.scanText
        }
        Say(text, Type.body, if (eye.problem.isEmpty()) mood.soft else mood.alert, Modifier.padding(bottom = 14.dp))
        // as tall as the page allows, but not a tower on a tablet
        Box(
            Modifier.weight(1f).heightIn(max = 620.dp).fillMaxWidth().padding(bottom = 24.dp)
                .clip(RoundedCornerShape(topStart = 32.dp, topEnd = 32.dp, bottomEnd = 32.dp, bottomStart = 9.dp)).background(Night),
            Alignment.Center,
        ) {
            if (allowed) {
                Canvas(Modifier.fillMaxSize()) {
                    eye.draw(this)
                    corners()
                }
            } else if (refused) {
                Column(Modifier.padding(24.dp), Arrangement.Center, Alignment.CenterHorizontally) {
                    Button(w.allow, Teal, Color.White) {
                        // Android asks only twice, after that the settings of the app are the only way
                        if (activity?.shouldShowRequestPermissionRationale(Manifest.permission.CAMERA) == true) {
                            ask.launch(Manifest.permission.CAMERA)
                        } else {
                            runCatching { context.startActivity(Intent(Settings.ACTION_APPLICATION_DETAILS_SETTINGS, Uri.fromParts("package", context.packageName, null))) }
                        }
                    }
                }
            }
        }
    }
}

private fun allowed(context: Context) = ContextCompat.checkSelfPermission(context, Manifest.permission.CAMERA) == PackageManager.PERMISSION_GRANTED

/** Where to hold the code. */
private fun DrawScope.corners() {
    val half = min(size.width, size.height) * .34f
    val arm = half * .34f
    val round = half * .13f
    val path = Path()
    for ((x, y) in listOf(-1 to -1, 1 to -1, 1 to 1, -1 to 1)) {
        val corner = Offset(center.x + x * half, center.y + y * half)
        path.moveTo(corner.x, corner.y - y * arm)
        path.lineTo(corner.x, corner.y - y * round)
        path.quadraticTo(corner.x, corner.y, corner.x - x * round, corner.y)
        path.lineTo(corner.x - x * arm, corner.y)
    }
    drawPath(path, Gold, style = Stroke(3.5.dp.toPx(), cap = StrokeCap.Round, join = StrokeJoin.Round))
}

private class Frame(val pixels: ByteArray, val width: Int, val height: Int, val turn: Int, val mirror: Boolean)

/** Takes grey pictures with the camera, shows them and looks for a code in them. */
@Stable
private class Eye {
    var problem by mutableStateOf("")
        private set
    private var count by mutableIntStateOf(0)
    private var bitmap: Bitmap? = null
    private var frame: Frame? = null
    private val matrix = Matrix()
    private val paint = Paint(Paint.FILTER_BITMAP_FLAG).apply { color = Light.toArgb() }

    /** Ends with a link, or with "" when there is no camera to look through. */
    suspend fun look(context: Context, owner: LifecycleOwner, rotation: () -> Int?): String {
        problem = ""
        val thread = Executors.newSingleThreadExecutor()
        val frames = MutableStateFlow<Frame?>(null)
        var stop = {}
        try {
            val provider = ProcessCameraProvider.awaitInstance(context)
            val back = provider.hasCamera(CameraSelector.DEFAULT_BACK_CAMERA)
            // sharp enough for a code that is not close, small enough to be quick
            val size = ResolutionSelector.Builder()
                .setResolutionStrategy(ResolutionStrategy(Size(1280, 720), ResolutionStrategy.FALLBACK_RULE_CLOSEST_LOWER_THEN_HIGHER)).build()
            val pictures = ImageAnalysis.Builder().setResolutionSelector(size).build()
            pictures.setAnalyzer(thread) { image -> image.use { frames.value = grey(it, !back) } }
            provider.unbindAll()
            val camera = provider.bindToLifecycle(owner, if (back) CameraSelector.DEFAULT_BACK_CAMERA else CameraSelector.DEFAULT_FRONT_CAMERA, pictures)
            stop = {
                camera.cameraInfo.cameraState.removeObservers(owner)
                provider.unbind(pictures)
            }
            camera.cameraInfo.cameraState.observe(owner) { if (it.error != null) problem = "camera" else if (problem == "camera") problem = "" }
            return coroutineScope {
                val shown = launch {
                    frames.filterNotNull().collect {
                        show(it)
                        rotation()?.let { now -> pictures.targetRotation = now }
                    }
                }
                find(frames).also { shown.cancel() }
            }
        } catch (e: CancellationException) {
            throw e
        } catch (_: Exception) {
            problem = "camera"
            return ""
        } finally {
            stop()
            thread.shutdown()
        }
    }

    /** Always looks at the newest picture; those that arrive meanwhile are only shown. */
    private suspend fun find(frames: MutableStateFlow<Frame?>): String {
        var last: Frame? = null
        while (true) {
            val next = frames.value
            if (next == null || next === last) {
                delay(20)
                continue
            }
            last = next
            val answer = withContext(Dispatchers.Default) { runCatching { Mobile.scan(next.pixels, next.width, next.height, next.width, false) } }
            answer.getOrNull()?.let { return it }
            if (answer.exceptionOrNull()?.message == "bad link") problem = "badcode"
        }
    }

    private fun show(next: Frame) {
        val old = bitmap
        val fits = old != null && old.width == next.width && old.height == next.height
        val target = if (fits) old else Bitmap.createBitmap(next.width, next.height, Bitmap.Config.ALPHA_8)
        target.copyPixelsFromBuffer(ByteBuffer.wrap(next.pixels))
        bitmap = target
        frame = next
        count++
    }

    /** The brightness is the opacity of the light colour on the dark ground, and the graphics chip does the rest. */
    fun draw(scope: DrawScope) = with(scope) {
        count // drawn again with every picture
        val picture = bitmap ?: return@with
        val f = frame ?: return@with
        val lying = f.turn % 180 != 0
        val scale = max(size.width / if (lying) f.height else f.width, size.height / if (lying) f.width else f.height)
        matrix.setTranslate(-f.width / 2f, -f.height / 2f)
        matrix.postRotate(f.turn.toFloat())
        matrix.postScale(if (f.mirror) -scale else scale, scale)
        matrix.postTranslate(size.width / 2, size.height / 2)
        drawContext.canvas.nativeCanvas.drawBitmap(picture, matrix, paint)
    }

    /** The brightness plane of a camera picture, without the gaps between its lines. */
    private fun grey(image: ImageProxy, mirror: Boolean): Frame {
        val plane = image.planes[0]
        val out = ByteArray(image.width * image.height)
        val from = plane.buffer
        for (y in 0 until image.height) {
            from.position(y * plane.rowStride)
            from.get(out, y * image.width, image.width)
        }
        return Frame(out, image.width, image.height, image.imageInfo.rotationDegrees, mirror)
    }
}
