package cn.quizlock.android

import android.app.Activity
import android.os.Bundle
import android.view.WindowInsets
import android.view.WindowManager
import android.widget.ScrollView

class ParentUnlockActivity : Activity() {
    private lateinit var engine: GuardEngine

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        engine = (application as QuizLockApp).engine
        if (!engine.configured || !engine.passwordReady) { finish(); return }
        window.addFlags(WindowManager.LayoutParams.FLAG_KEEP_SCREEN_ON)
        val content = Ui.column(this)
        content.addView(Ui.title(this, "家长解锁"))
        content.addView(Ui.text(this, "输入家长密码解锁并停用本次守护。程序重新启动后自动开启；返回首页也可无需密码立即启用。"))
        val password = Ui.field(this, "家长密码", true)
        val error = Ui.text(this, "")
        content.addView(password)
        content.addView(error)
        val submit = Ui.button(this, "验证并解锁", true) {}
        submit.setOnClickListener {
            submit.isEnabled = false
            engine.suspend(password.text.toString()) { message ->
                password.text.clear()
                submit.isEnabled = true
                if (isDestroyed || isFinishing) return@suspend
                if (message == null) finish() else error.text = message
            }
        }
        content.addView(submit)
        content.addView(Ui.button(this, "返回答题") { finish() })
        val scroll = ScrollView(this).apply { isFillViewport = true; addView(content) }
        scroll.setOnApplyWindowInsetsListener { view, insets ->
            val bars = insets.getInsets(WindowInsets.Type.systemBars() or WindowInsets.Type.displayCutout())
            val keyboard = insets.getInsets(WindowInsets.Type.ime())
            view.setPadding(bars.left, bars.top, bars.right, maxOf(bars.bottom, keyboard.bottom))
            insets
        }
        setContentView(scroll)
    }

    override fun onResume() {
        super.onResume()
        if (::engine.isInitialized) engine.parentUiVisible = true
    }

    override fun onPause() {
        if (::engine.isInitialized) engine.parentUiVisible = false
        super.onPause()
    }
}
