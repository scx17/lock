package cn.quizlock.android

import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent

class BootReceiver : BroadcastReceiver() {
    override fun onReceive(context: Context, intent: Intent) {
        if (intent.action !in setOf(Intent.ACTION_BOOT_COMPLETED, Intent.ACTION_MY_PACKAGE_REPLACED)) return
        if (intent.action == Intent.ACTION_MY_PACKAGE_REPLACED) (context.applicationContext as QuizLockApp).updater.reconcileInstalled()
        val engine = (context.applicationContext as QuizLockApp).engine
        if (engine.configured && engine.state.optBoolean("guardStarted")) {
            runCatching { context.startForegroundService(Intent(context, GuardService::class.java)) }
                .onFailure {
                    GuardNotifications.createChannels(context)
                    context.getSystemService(android.app.NotificationManager::class.java)
                        .notify(1, GuardNotifications.status(context, "请点此打开应用恢复守护"))
                }
        }
    }
}
