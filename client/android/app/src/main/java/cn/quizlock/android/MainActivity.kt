package cn.quizlock.android

import android.Manifest
import android.app.Activity
import android.app.AlertDialog
import android.content.Intent
import android.content.pm.PackageManager
import androidx.core.net.toUri
import android.os.Build
import android.os.Bundle
import android.os.Handler
import android.os.Looper
import android.provider.Settings
import android.view.View
import android.view.Gravity
import android.view.WindowInsets
import android.widget.LinearLayout
import android.widget.Button
import android.widget.ScrollView
import android.widget.TextView
import android.widget.Toast

class MainActivity : Activity() {
    private val handler = Handler(Looper.getMainLooper())
    private lateinit var engine: GuardEngine
    private var status: TextView? = null
    private var permissions: TextView? = null
    private var details: TextView? = null
    private var enableButton: Button? = null
    private val dialogs = mutableSetOf<AlertDialog>()
    private val refresh = object : Runnable {
        override fun run() {
            if (::engine.isInitialized) updateStatus()
            handler.postDelayed(this, 1000)
        }
    }

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        runCatching { engine = (application as QuizLockApp).engine }.onFailure {
            setContentView(Ui.column(this).apply {
                addView(Ui.title(this@MainActivity, "需要家长恢复"))
                addView(Ui.text(this@MainActivity, "无法读取受保护的本地状态。请保留应用数据，并联系维护人员。"))
            })
            return
        }
        render()
    }

    override fun onResume() {
        super.onResume()
        if (::engine.isInitialized && engine.configured && engine.state.optBoolean("guardStarted") && !engine.running) {
            startForegroundService(Intent(this, GuardService::class.java))
        }
        handler.post(refresh)
    }

    override fun onPause() {
        handler.removeCallbacksAndMessages(null)
        super.onPause()
    }

    override fun onStop() {
        dialogs.toList().forEach { it.dismiss() }
        super.onStop()
    }

    private fun showDialog(dialog: AlertDialog) {
        dialogs.add(dialog)
        dialog.setOnDismissListener { dialogs.remove(dialog) }
        dialog.show()
    }

    private fun render() {
        val content = Ui.column(this)
        content.addView(Ui.text(this, "Q U I Z L O C K", 13f).apply { setTextColor(Ui.green) })
        content.addView(Ui.title(this, "答题之后，\n继续探索。"))
        val scroll = ScrollView(this).apply { isFillViewport = true; addView(content) }
        val shell = Ui.column(this, 0)
        shell.addView(Ui.button(this, "关闭设置") { finish() }.apply {
            layoutParams = LinearLayout.LayoutParams(-2, -2).apply {
                gravity = Gravity.END
                setMargins(0, Ui.dp(this@MainActivity, 8), Ui.dp(this@MainActivity, 16), 0)
            }
        })
        shell.addView(scroll, LinearLayout.LayoutParams(-1, 0, 1f))
        shell.setOnApplyWindowInsetsListener { view, insets ->
            val bars = insets.getInsets(WindowInsets.Type.systemBars() or WindowInsets.Type.displayCutout())
            view.setPadding(bars.left, bars.top, bars.right, bars.bottom)
            insets
        }
        setContentView(shell)
        if (!engine.configured) {
            content.addView(Ui.text(this, "设置管理密码即可离线运行；绑定后台可同步题库、策略和更新。未授权时到点只锁屏，不出题。"))
            val address = Ui.field(this, "服务器地址").apply { setText(R.string.default_server) }
            val code = Ui.field(this, "一次性登记凭据")
            val password = Ui.field(this, "家长密码（至少 6 位）", true)
            val confirm = Ui.field(this, "再次输入家长密码", true)
            listOf(address, code, password, confirm).forEach(content::addView)
            val result = Ui.text(this, "在管理后台的“设备管理”生成登记凭据，10 分钟内有效。")
            content.addView(result)
            val bind = Ui.button(this, "绑定这台设备", true) {}
            bind.setOnClickListener {
                if (password.text.toString() != confirm.text.toString()) { result.text = "两次密码不一致"; return@setOnClickListener }
                bind.isEnabled = false
                result.text = "正在连接…"
                engine.register(address.text.toString(), code.text.toString(), password.text.toString()) { error ->
                    if (isDestroyed) return@register
                    if (error != null) { result.text = error; bind.isEnabled = true }
                    else { password.text.clear(); confirm.text.clear(); render() }
                }
            }
            content.addView(bind)
            content.addView(Ui.button(this, "设置密码，先离线使用", true) {
                if (password.text.toString() != confirm.text.toString()) { result.text = "两次密码不一致"; return@button }
                engine.configureOffline(password.text.toString()) { error ->
                    if (isDestroyed) return@configureOffline
                    if (error != null) result.text = error else { password.text.clear(); confirm.text.clear(); render() }
                }
            })
        } else {
            status = Ui.title(this, "准备守护").apply { textSize = 23f }
            content.addView(status)
            permissions = Ui.text(this, "")
            content.addView(permissions)
            content.addView(Ui.button(this, "1. 允许显示在其他应用上层") {
                openSettings(Intent(Settings.ACTION_MANAGE_OVERLAY_PERMISSION, "package:$packageName".toUri()))
            })
            content.addView(Ui.button(this, "2. 允许守护通知") {
                if (Build.VERSION.SDK_INT >= 33 && checkSelfPermission(Manifest.permission.POST_NOTIFICATIONS) != PackageManager.PERMISSION_GRANTED) {
                    requestPermissions(arrayOf(Manifest.permission.POST_NOTIFICATIONS), 1)
                } else openSettings(Intent(Settings.ACTION_APP_NOTIFICATION_SETTINGS).putExtra(Settings.EXTRA_APP_PACKAGE, packageName))
            })
            content.addView(Ui.button(this, "家长设置：授权、间隔与密码") { parentGate { parentSettings(it) } })
            enableButton = Ui.button(this, "启用守护", true) {
                engine.enable { error ->
                    if (error != null) toast(error) else {
                        startForegroundService(Intent(this, GuardService::class.java))
                        updateStatus(); toast("守护已启用")
                    }
                }
            }
            content.addView(enableButton)
            content.addView(Ui.button(this, "立即同步") { engine.syncNow(); updateStatus() })
            content.addView(Ui.button(this, "版本更新") { startActivity(Intent(this, UpdateActivity::class.java)) })
            details = Ui.text(this, "", 14f).apply { setTextIsSelectable(true) }
            content.addView(details)
            content.addView(Ui.text(this, "Redmi／小米：请在系统设置中允许自启动，并把电池策略设为“无限制”。权限被撤销或应用被强行停止后，需要家长重新恢复守护。", 14f))
            content.addView(Ui.text(this, "停用后点击“启用守护”即可重新计时，无需验证密码。关闭设置不会停止守护。到时答题界面持续覆盖桌面，按 Home 不解除本轮。", 14f))
            content.addView(Ui.text(this, "基础5分钟出题，30分钟使用后休息10分钟；答对奖励仅延后下一次出题和休息，最多30分钟。断网使用本地题库和本机授权。", 14f))
            updateStatus()
        }
    }

    private fun updateStatus() {
        if (!engine.configured) return
        val ready = GuardPermissions.ready(this)
        enableButton?.text = if (engine.enabled && engine.running) "守护已启用" else "启用守护"
        enableButton?.isEnabled = !engine.enabled || !engine.running
        status?.text = when {
            !engine.enabled -> "已停用 · 点击启用守护重新计时"
            !ready -> "等待系统权限"
            !engine.running -> "点击下方开始守护"
            engine.resting -> "休息中 · ${engine.holdSeconds} 秒后恢复"
            engine.phase == "Restoring" -> "正在恢复本轮"
            engine.locked -> "本轮已锁定屏幕 · 请完成答题"
            engine.timer() == null -> "正在同步首轮策略"
            else -> "守护中 · ${engine.remainingSeconds()} 秒后答题"
        }
        permissions?.text = getString(R.string.permission_status, if (Settings.canDrawOverlays(this)) "已授权" else "未授权")
        details?.text = getString(R.string.device_details, if (engine.connected) "已连接服务器" else "未连接服务器",
            engine.licenseLabel, engine.server, engine.machineId, if (engine.lastError.isNotEmpty()) "\n${engine.lastError}" else "")
        details?.append("\n本地题库 ${engine.questionCount} 道 · 待补报 ${engine.pendingAnswers} 次")
    }

    private fun parentGate(action: (String) -> Unit) {
        val password = Ui.field(this, "家长密码", true)
        val box = Ui.column(this).apply { addView(password) }
        val error = Ui.text(this, "")
        box.addView(error)
        val dialog = AlertDialog.Builder(this).setTitle("家长验证").setView(box)
            .setNegativeButton("取消", null).setPositiveButton("验证", null).create()
        dialog.setOnShowListener {
            val button = dialog.getButton(AlertDialog.BUTTON_POSITIVE)
            button.setOnClickListener {
                button.isEnabled = false
                val secret = password.text.toString()
                engine.verifyPassword(secret) { valid, message ->
                    password.text.clear()
                    button.isEnabled = true
                    if (!dialog.isShowing || isDestroyed) return@verifyPassword
                    if (valid) { dialog.dismiss(); action(secret) } else error.text = message
                }
            }
        }
        showDialog(dialog)
    }

    private fun parentSettings(password: String) {
        AlertDialog.Builder(this).setTitle("家长设置").setItems(arrayOf("输入产品授权码", "修改家长密码", "解锁并停用守护", "打开系统电池设置", "锁屏间隔与选题范围", "后台绑定与同步")) { _, which ->
            when (which) {
                0 -> {
                    val code = Ui.field(this, "完整授权码").apply { setSingleLine(false); minLines = 3 }
                    AlertDialog.Builder(this).setTitle("产品授权").setView(Ui.column(this).apply { addView(code) })
                        .setNegativeButton("取消", null).setPositiveButton("保存并校验") { _, _ ->
                            engine.setLicense(code.text.toString()) { error -> toast(error ?: "授权已在本机校验并保存") }
                        }.create().also(::showDialog)
                }
                1 -> changePassword(password)
                2 -> engine.suspend(password) { error -> updateStatus(); toast(error ?: "已解锁并停用；点击启用守护可重新开始") }
                3 -> openSettings(Intent(Settings.ACTION_IGNORE_BATTERY_OPTIMIZATION_SETTINGS))
                4 -> LocalSettingsDialog.show(this, engine, password, ::showDialog)
                5 -> bindServer()
            }
        }.setNegativeButton("关闭", null).create().also(::showDialog)
    }

    private fun bindServer() {
        if (engine.bound) { toast("已绑定 ${engine.server}，正在同步"); engine.syncNow(); return }
        val address = Ui.field(this, "HTTPS 服务器地址")
        val code = Ui.field(this, "一次性登记凭据")
        val message = Ui.text(this, "保留本机授权、密码和当前计时。")
        val dialog = AlertDialog.Builder(this).setTitle("绑定后台")
            .setView(Ui.column(this).apply { addView(address); addView(code); addView(message) })
            .setNegativeButton("关闭", null).setPositiveButton("保存并同步", null).create()
        dialog.setOnShowListener {
            dialog.getButton(AlertDialog.BUTTON_POSITIVE).setOnClickListener {
                engine.register(address.text.toString(), code.text.toString(), "") { error ->
                    if (dialog.isShowing) message.text = error ?: "配置已保存，正在登记和同步"
                }
            }
        }
        showDialog(dialog)
    }

    private fun changePassword(old: String) {
        val password = Ui.field(this, "新家长密码", true)
        val confirm = Ui.field(this, "确认新密码", true)
        val error = Ui.text(this, "")
        val dialog = AlertDialog.Builder(this).setTitle("修改家长密码")
            .setView(Ui.column(this).apply { addView(password); addView(confirm); addView(error) })
            .setNegativeButton("取消", null).setPositiveButton("保存", null).create()
        dialog.setOnShowListener {
            dialog.getButton(AlertDialog.BUTTON_POSITIVE).setOnClickListener {
                if (password.text.toString() != confirm.text.toString()) { error.text = "两次密码不一致"; return@setOnClickListener }
                dialog.getButton(AlertDialog.BUTTON_POSITIVE).isEnabled = false
                engine.changePassword(old, password.text.toString()) { message ->
                    if (!dialog.isShowing || isDestroyed) return@changePassword
                    dialog.getButton(AlertDialog.BUTTON_POSITIVE).isEnabled = true
                    if (message == null) { dialog.dismiss(); toast("家长密码已修改") } else error.text = message
                }
            }
        }
        showDialog(dialog)
    }

    private fun openSettings(intent: Intent) {
        runCatching { startActivity(intent) }.onFailure { toast("请在系统设置中手动为答题锁屏授权") }
    }
    private fun toast(text: String) { Toast.makeText(this, text, Toast.LENGTH_LONG).show() }
}
