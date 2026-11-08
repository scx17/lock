package cn.quizlock.android

import android.content.Context
import android.provider.Settings

object GuardPermissions {
    fun ready(context: Context) = Settings.canDrawOverlays(context)
}
