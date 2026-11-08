package cn.quizlock.android

import android.app.Application

class QuizLockApp : Application() {
    val engine: GuardEngine by lazy { GuardEngine(this) }
    val updater: AndroidUpdater by lazy { AndroidUpdater(this, engine) }
}
