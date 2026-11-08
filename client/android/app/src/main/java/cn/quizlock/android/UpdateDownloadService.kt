package cn.quizlock.android

import android.app.Notification
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.app.Service
import android.content.Intent
import android.os.Handler
import android.os.IBinder
import android.os.Looper
import java.util.concurrent.atomic.AtomicBoolean

class UpdateDownloadService : Service() {
    private val handler = Handler(Looper.getMainLooper())
    private val updater get() = (application as QuizLockApp).updater
    private var cancellation: AtomicBoolean? = null
    private val progress = object : Runnable {
        override fun run() {
            getSystemService(NotificationManager::class.java).notify(2, notification())
            handler.postDelayed(this, 1000)
        }
    }
    private fun notification(): Notification {
        val size = updater.release?.size ?: 1L
        val percent = (updater.downloadedBytes * 100 / size).toInt().coerceIn(0, 100)
        return Notification.Builder(this, "updates").setSmallIcon(R.drawable.ic_quizlock)
            .setContentTitle("正在下载客户端更新").setContentText("$percent% · 答题守护继续运行")
            .setProgress(100, percent, false).setOngoing(true).setOnlyAlertOnce(true)
            .setContentIntent(PendingIntent.getActivity(this, 2, Intent(this, UpdateActivity::class.java), PendingIntent.FLAG_IMMUTABLE)).build()
    }
    override fun onCreate() {
        super.onCreate()
        getSystemService(NotificationManager::class.java).createNotificationChannel(NotificationChannel("updates", "版本更新", NotificationManager.IMPORTANCE_LOW))
        startForeground(2, notification())
    }
    override fun onStartCommand(intent: Intent?, flags: Int, startId: Int): Int {
        cancellation = updater.performDownload { stopSelf() } ?: cancellation
        handler.removeCallbacks(progress)
        handler.post(progress)
        return START_NOT_STICKY
    }
    override fun onTimeout(startId: Int, fgsType: Int) { cancellation?.set(true); stopSelf() }
    override fun onDestroy() {
        handler.removeCallbacksAndMessages(null)
        cancellation?.set(true)
        super.onDestroy()
    }
    override fun onBind(intent: Intent?): IBinder? = null
}
