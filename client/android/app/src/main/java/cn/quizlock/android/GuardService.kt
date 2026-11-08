package cn.quizlock.android

import android.app.KeyguardManager
import android.app.Service
import android.content.Intent
import android.os.Handler
import android.os.IBinder
import android.os.Looper
import android.os.PowerManager

class GuardService : Service() {
    private val handler = Handler(Looper.getMainLooper())
    private lateinit var engine: GuardEngine
    private lateinit var overlay: QuizOverlay
    private lateinit var audio: GuardAudio
    private var notificationText = ""
    private val tick = object : Runnable {
        override fun run() {
            val ready = GuardPermissions.ready(this@GuardService)
            engine.tick(ready)
            (application as QuizLockApp).updater.tick()
            val interactive = getSystemService(PowerManager::class.java).isInteractive &&
                !getSystemService(KeyguardManager::class.java).isKeyguardLocked
            if (ready && interactive && engine.locked && !engine.parentUiVisible) overlay.show()
            else overlay.hide()
            audio.apply(engine.locked)
            if (engine.phase == "Restoring") { overlay.hide(); engine.restored() }
            val text = when {
                !ready -> "权限不足，请打开应用完成授权"
                !engine.enabled -> "已停用，打开应用可直接启用"
                engine.resting -> "休息中 · ${engine.holdSeconds} 秒后恢复"
                engine.locked -> "本轮已锁定屏幕，请完成答题或由家长解锁"
                engine.timer() == null -> "正在同步首轮策略"
                else -> "守护中 · 距离下一轮 ${engine.remainingSeconds()} 秒"
            }
            if (text != notificationText) {
                notificationText = text
                getSystemService(android.app.NotificationManager::class.java).notify(1, GuardNotifications.status(this@GuardService, text))
            }
            handler.postDelayed(this, 750)
        }
    }

    override fun onCreate() {
        super.onCreate()
        GuardNotifications.createChannels(this)
        startForeground(1, GuardNotifications.status(this, "正在恢复守护状态"))
        engine = (application as QuizLockApp).engine
        engine.running = true
        overlay = QuizOverlay(this, engine)
        audio = GuardAudio(this, engine)
        handler.post(tick)
    }

    override fun onStartCommand(intent: Intent?, flags: Int, startId: Int): Int = START_STICKY
    override fun onBind(intent: Intent?): IBinder? = null
    override fun onDestroy() {
        handler.removeCallbacksAndMessages(null)
        overlay.hide()
        if (!engine.locked) audio.apply(false) else audio.abandonFocus()
        engine.running = false
        super.onDestroy()
    }
}
