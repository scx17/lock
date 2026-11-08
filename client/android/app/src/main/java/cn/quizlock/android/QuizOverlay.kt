package cn.quizlock.android

import android.annotation.SuppressLint
import android.content.Context
import android.content.Intent
import android.graphics.PixelFormat
import androidx.core.graphics.drawable.toDrawable
import android.graphics.drawable.InsetDrawable
import android.graphics.drawable.LayerDrawable
import android.view.Gravity
import android.view.KeyEvent
import android.view.WindowManager
import android.view.WindowInsets
import android.webkit.CookieManager
import android.webkit.WebResourceRequest
import android.webkit.WebResourceResponse
import android.webkit.WebSettings
import android.webkit.WebView
import android.webkit.WebViewClient
import android.widget.LinearLayout
import android.widget.TextView
import java.io.ByteArrayInputStream

internal class QuizOverlay(private val context: Context, private val engine: GuardEngine) {
    private val windows = context.getSystemService(WindowManager::class.java)
    private var root: LinearLayout? = null
    private var web: WebView? = null
    private var status: TextView? = null
    private var loadedUrl = ""

    @SuppressLint("SetJavaScriptEnabled")
    fun show() {
        if (root == null) {
            val content = Ui.column(context, 16).apply {
                setOnApplyWindowInsetsListener { view, insets ->
                    val bars = insets.getInsets(WindowInsets.Type.systemBars() or WindowInsets.Type.displayCutout())
                    val keyboard = insets.getInsets(WindowInsets.Type.ime())
                    val padding = Ui.dp(context, 16)
                    // 系统栏图标由 Android 绘制，底色兼顾深浅图标的辨识度。
                    view.background = LayerDrawable(arrayOf(
                        Ui.systemBarBackground.toDrawable(),
                        InsetDrawable(Ui.background.toDrawable(), bars.left, bars.top, bars.right, bars.bottom),
                    ))
                    view.setPadding(padding + bars.left, padding + bars.top, padding + bars.right,
                        padding + maxOf(bars.bottom, keyboard.bottom))
                    insets
                }
                isFocusableInTouchMode = true
                setOnKeyListener { _, code, event ->
                    code == KeyEvent.KEYCODE_BACK && event.action == KeyEvent.ACTION_UP
                }
            }
            content.addView(Ui.text(context, "答题时间", 22f))
            status = Ui.text(context, "正在准备本轮题目…", 14f)
            content.addView(status)
            content.addView(Ui.button(context, "家长解锁并停用") {
                context.startActivity(Intent(context, ParentUnlockActivity::class.java).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK))
            })
            val origin = engine.endpoint
            val browser = WebView(context).apply {
                setBackgroundColor(Ui.background)
                settings.javaScriptEnabled = true
                settings.domStorageEnabled = false
                settings.allowFileAccess = false
                settings.allowContentAccess = false
                settings.javaScriptCanOpenWindowsAutomatically = false
                settings.setSupportMultipleWindows(false)
                settings.mixedContentMode = WebSettings.MIXED_CONTENT_NEVER_ALLOW
                settings.safeBrowsingEnabled = true
                settings.mediaPlaybackRequiresUserGesture = true
                settings.setGeolocationEnabled(false)
                CookieManager.getInstance().setAcceptCookie(false)
                CookieManager.getInstance().setAcceptThirdPartyCookies(this, false)
                webViewClient = object : WebViewClient() {
                    override fun onPageFinished(view: WebView, url: String) {
                        if (url == loadedUrl && engine.locked) engine.ready()
                    }
                    override fun shouldOverrideUrlLoading(view: WebView, request: WebResourceRequest): Boolean = request.url.toString() != loadedUrl
                    override fun shouldInterceptRequest(view: WebView, request: WebResourceRequest): WebResourceResponse? {
                        if (ServerAddress.allowsResource(origin, request.url.toString())) return null
                        return WebResourceResponse("text/plain", "UTF-8", 403, "Blocked", emptyMap(), ByteArrayInputStream(byteArrayOf()))
                    }
                    override fun onReceivedError(view: WebView, request: WebResourceRequest, error: android.webkit.WebResourceError) {
                        if (request.isForMainFrame) status?.text = "题目加载失败，请重试；家长密码仍可解锁"
                    }
                }
            }
            web = browser
            content.addView(browser, LinearLayout.LayoutParams(-1, 0, 1f))
            content.addView(Ui.button(context, "重试连接／加载题目") { engine.syncNow(); web?.reload() })
            val params = WindowManager.LayoutParams(-1, -1, WindowManager.LayoutParams.TYPE_APPLICATION_OVERLAY,
                WindowManager.LayoutParams.FLAG_LAYOUT_IN_SCREEN or WindowManager.LayoutParams.FLAG_KEEP_SCREEN_ON, PixelFormat.OPAQUE).apply {
                title = "QuizLock Quiz"
                gravity = Gravity.TOP or Gravity.START
                setFitInsetsTypes(0)
                layoutInDisplayCutoutMode = WindowManager.LayoutParams.LAYOUT_IN_DISPLAY_CUTOUT_MODE_ALWAYS
            }
            try {
                windows.addView(content, params)
                root = content
            } catch (_: WindowManager.BadTokenException) {
                browser.destroy()
                web = null
                return
            } catch (_: SecurityException) {
                browser.destroy()
                web = null
                return
            }
        }
        val url = engine.playUrl
        status?.text = when {
            engine.resting -> "休息10分钟，剩余 ${engine.holdSeconds} 秒；结束后恢复原出题倒计时"
            !engine.authorized -> "${engine.licenseLabel} · 本轮只锁屏，请由家长解锁或在后台停用"
            engine.lastError.isNotEmpty() -> engine.lastError
            url.isEmpty() -> "正在准备本机题库…"
            else -> "本地题库 ${engine.questionCount} 道 · ${if (engine.connected) "在线" else "离线判题"} · 答对且本轮满30秒后恢复"
        }
        if (url.isNotEmpty() && url != loadedUrl) {
            loadedUrl = url
            web?.loadUrl(url)
        }
    }

    fun hide() {
        val content = root ?: return
        windows.removeView(content)
        web?.stopLoading()
        web?.destroy()
        root = null
        web = null
        status = null
        loadedUrl = ""
    }
}
