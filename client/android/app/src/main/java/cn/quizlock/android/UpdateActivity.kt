package cn.quizlock.android

import androidx.activity.ComponentActivity
import androidx.activity.result.contract.ActivityResultContracts
import android.app.AlertDialog
import android.content.Intent
import androidx.core.net.toUri
import android.os.Bundle
import android.os.Handler
import android.os.Looper
import android.provider.Settings
import android.view.WindowInsets
import android.widget.Button
import android.widget.ScrollView
import android.widget.TextView

class UpdateActivity : ComponentActivity() {
    private val handler = Handler(Looper.getMainLooper())
    private lateinit var updater: AndroidUpdater
    private lateinit var engine: GuardEngine
    private lateinit var versions: TextView
    private lateinit var notes: TextView
    private lateinit var status: TextView
    private lateinit var download: Button
    private lateinit var install: Button
    private var passwordDialog: AlertDialog? = null
    private val installer = registerForActivityResult(ActivityResultContracts.StartActivityForResult()) { updater.installerReturned() }
    private val refresh = object : Runnable {
        override fun run() { updater.tick(); render(); handler.postDelayed(this, 500) }
    }

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        engine = (application as QuizLockApp).engine
        updater = (application as QuizLockApp).updater
        val content = Ui.column(this)
        content.addView(Ui.title(this, "版本更新"))
        versions = Ui.text(this, "")
        notes = Ui.text(this, "")
        status = Ui.text(this, "")
        content.addView(versions)
        content.addView(notes)
        content.addView(Ui.text(this, "更新保留设备绑定、家长密码、设置与当前周期。下载不影响守护；安装需家长密码和系统确认，锁屏期间暂缓安装。", 14f))
        content.addView(status)
        content.addView(Ui.button(this, "检查新版本") { updater.check(); render() })
        download = Ui.button(this, "验证家长密码并下载", true) {
            val id = updater.release?.id ?: return@button
            prompt { password, done -> updater.requestDownload(password, id, done) }
        }
        install = Ui.button(this, "验证家长密码并安装", true) {
            val id = updater.release?.id ?: return@button
            prompt { password, done -> updater.requestInstall(password, id, this, done) }
        }
        content.addView(download)
        content.addView(install)
        content.addView(Ui.button(this, "返回") { finish() })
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
        updater.bind(this)
        handler.post(refresh)
        updater.tick()
    }
    override fun onPause() {
        updater.unbind(this)
        handler.removeCallbacksAndMessages(null)
        passwordDialog?.dismiss()
        super.onPause()
    }

    private fun render() {
        val candidate = updater.release
        versions.text = getString(R.string.update_versions, updater.currentVersion, updater.currentCode,
            candidate?.let { "${it.versionName}（${it.versionCode}）" } ?: "暂无更高版本")
        notes.text = candidate?.notes ?: "联网后自动检查服务器发布的新版本。"
        val label = when (updater.phase) {
            "available" -> "发现新版本，输入家长密码后下载"
            "downloading" -> "正在下载 ${updater.downloadedBytes * 100 / (candidate?.size ?: 1L)}%"
            "ready" -> if (engine.locked) "安装包已校验，答题结束后可安装" else "安装包已校验，可以确认安装"
            "preparing" -> "正在再次校验安装包并准备安装"
            "installing" -> "等待系统完成安装；取消后可重新确认"
            "installed" -> "已更新至当前版本"
            "error" -> "更新未完成，可重试"
            else -> if (updater.error.isEmpty()) "当前已是最新发布版本" else "暂时无法确认最新版本"
        }
        status.text = if (updater.error.isEmpty()) label else label + "\n" + updater.error
        download.isEnabled = candidate != null && !updater.busy && updater.phase in setOf("available", "error")
        install.isEnabled = candidate != null && !engine.locked && !updater.operationInFlight && updater.phase in setOf("ready", "installing")
    }

    private fun prompt(action: (String, (String?) -> Unit) -> Unit) {
        val password = Ui.field(this, "家长密码", true)
        val error = Ui.text(this, "")
        val dialog = AlertDialog.Builder(this).setTitle("家长验证")
            .setView(Ui.column(this).apply { addView(password); addView(error) })
            .setNegativeButton("取消", null).setPositiveButton("确认", null).create()
        passwordDialog = dialog
        dialog.setOnShowListener {
            val button = dialog.getButton(AlertDialog.BUTTON_POSITIVE)
            button.setOnClickListener {
                button.isEnabled = false
                action(password.text.toString()) { message ->
                    password.text.clear()
                    button.isEnabled = true
                    if (!dialog.isShowing || isDestroyed) return@action
                    if (message == null) dialog.dismiss() else error.text = message
                }
            }
        }
        dialog.show()
    }

    fun launchSystemInstaller(intent: Intent) { installer.launch(intent) }

    fun openInstallPermission() {
        startActivity(Intent(Settings.ACTION_MANAGE_UNKNOWN_APP_SOURCES, "package:$packageName".toUri()))
    }
}
