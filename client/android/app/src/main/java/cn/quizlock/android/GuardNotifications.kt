package cn.quizlock.android

import android.Manifest
import android.app.Notification
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.content.Context
import android.content.Intent
import android.content.pm.PackageManager
import android.os.Build
import org.json.JSONObject
import java.time.Instant

object GuardNotifications {
    private const val CHANNEL = "guard"
    fun createChannels(context: Context) {
        val manager = context.getSystemService(NotificationManager::class.java)
        manager.createNotificationChannel(NotificationChannel(CHANNEL, "答题守护", NotificationManager.IMPORTANCE_LOW))
        manager.createNotificationChannel(NotificationChannel("reminders", "家长提醒", NotificationManager.IMPORTANCE_DEFAULT))
    }

    fun status(context: Context, text: String): Notification = Notification.Builder(context, CHANNEL)
        .setSmallIcon(cn.quizlock.android.R.drawable.ic_quizlock).setContentTitle("答题锁屏")
        .setContentText(text).setOngoing(true).setOnlyAlertOnce(true)
        .setContentIntent(PendingIntent.getActivity(context, 0, Intent(context, MainActivity::class.java), PendingIntent.FLAG_IMMUTABLE))
        .build()

    fun reminder(context: Context, message: JSONObject): Boolean {
        if (Build.VERSION.SDK_INT >= 33 && context.checkSelfPermission(Manifest.permission.POST_NOTIFICATIONS) != PackageManager.PERMISSION_GRANTED) return false
        if (!context.getSystemService(NotificationManager::class.java).areNotificationsEnabled()) return false
        if (Instant.parse(message.getString("expiresAt")).isBefore(Instant.now())) return false
        context.getSystemService(NotificationManager::class.java).notify(message.getString("deliveryId").hashCode(),
            Notification.Builder(context, "reminders").setSmallIcon(cn.quizlock.android.R.drawable.ic_quizlock)
                .setContentTitle("家长提醒").setContentText(message.getString("content"))
                .setStyle(Notification.BigTextStyle().bigText(message.getString("content")))
                .setContentIntent(PendingIntent.getActivity(context, 0, Intent(context, MainActivity::class.java), PendingIntent.FLAG_IMMUTABLE))
                .setAutoCancel(true).build())
        return true
    }

    fun updateAvailable(context: Context, version: String): Boolean {
        if (Build.VERSION.SDK_INT >= 33 && context.checkSelfPermission(Manifest.permission.POST_NOTIFICATIONS) != PackageManager.PERMISSION_GRANTED) return false
        val manager = context.getSystemService(NotificationManager::class.java)
        if (!manager.areNotificationsEnabled()) return false
        manager.createNotificationChannel(NotificationChannel("updates", "版本更新", NotificationManager.IMPORTANCE_LOW))
        manager.notify(3, Notification.Builder(context, "updates").setSmallIcon(R.drawable.ic_quizlock)
            .setContentTitle("发现客户端新版本").setContentText("版本 $version，打开后由家长确认更新")
            .setContentIntent(PendingIntent.getActivity(context, 3, Intent(context, UpdateActivity::class.java), PendingIntent.FLAG_IMMUTABLE))
            .setAutoCancel(true).build())
        return true
    }
}
