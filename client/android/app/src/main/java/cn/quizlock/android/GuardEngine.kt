package cn.quizlock.android

import android.annotation.SuppressLint
import android.content.Context
import android.content.Intent
import android.os.Handler
import android.os.Looper
import android.os.SystemClock
import android.provider.Settings
import cn.quizlock.shared.mobilecore.Clock
import cn.quizlock.shared.mobilecore.Mobilecore
import org.json.JSONObject
import java.io.File
import java.security.MessageDigest
import java.util.concurrent.Executors

data class GuardCycle(val id: String, val intervalSeconds: Int, val policyVersion: Long)

// 原生层只负责平台权限、显示及线程调度；判题、周期、奖励和同步复用 Windows 引擎。
class GuardEngine(private val context: Context) {
    private val store = StateStore(context)
    internal val state = store.read()
    private val main = Handler(Looper.getMainLooper())
    private val worker = Executors.newSingleThreadExecutor()
    private var snapshot = JSONObject()
    private var status = JSONObject()
    private var connection = JSONObject()
    private var tickPending = false
    private var restorePending = false
    private val displayed = state.optJSONArray("displayedReminders").strings().toMutableSet()
    var running = false
    var parentUiVisible = false
    var lastError = ""
        private set
    val bootCount get() = Settings.Global.getInt(context.contentResolver, Settings.Global.BOOT_COUNT)
    val machineId: String by lazy { readMachineId() }
    private val clock = object : Clock {
        override fun nowMillis() = System.currentTimeMillis()
        override fun uptimeNanos() = SystemClock.uptimeMillis() * 1_000_000L
        override fun bootID() = bootCount.toString()
    }
    private val core = run {
        val legacy = if (!state.optBoolean("coreImported") && state.has("passwordHash")) JSONObject(state.toString()).apply {
            optJSONObject("cycle")?.let { cycle ->
                val limit = cycle.getLong("intervalSeconds") * 1000
                val elapsed = if (optBoolean("locked") || cycle.optInt("boot", -1) != bootCount) limit
                    else (SystemClock.elapsedRealtime() - cycle.getLong("startedAt")).coerceAtLeast(0)
                put("legacyElapsedNanos", elapsed * 1_000_000L)
            }
        }.toString() else ""
        Mobilecore.newRuntime(File(context.noBackupFilesDir, "core").apply { mkdirs() }.absolutePath,
            machineId, BuildConfig.VERSION_NAME, legacy, clock)
    }

    init {
        applySnapshot(JSONObject(core.call("{\"op\":\"status\"}")))
        if (!state.optBoolean("coreImported")) {
            val preserved = setOf("guardStarted", "androidUpdate", "displayedReminders")
            state.keys().asSequence().toList().filter { it !in preserved }.forEach(state::remove)
            state.put("coreImported", true)
            save()
        }
    }

    val bound get() = deviceToken.isNotEmpty()
    val configured get() = passwordReady
    val enabled get() = status.optString("mode") == "enabled"
    val phase get() = status.optString("phase", "NotReady")
    val locked get() = enabled && phase in setOf("StartingQuiz", "Locked")
    val resting get() = locked && status.optString("reason") == "rest"
    val server get() = connection.optString("server")
    val deviceToken get() = connection.optString("token")
    val deviceId get() = connection.optString("deviceId")
    val endpoint get() = snapshot.optString("endpoint")
    val playUrl get() = if (locked) status.optString("playUrl") else ""
    val passwordReady get() = status.optBoolean("passwordReady")
    val authorized get() = status.optJSONObject("license")?.optBoolean("authorized") == true
    val licenseLabel get() = status.optJSONObject("license")?.optString("label") ?: "未授权"
    val connected get() = status.optBoolean("connected")
    val receivedVersion get() = status.optLong("receivedPolicyVersion")
    val questionCount get() = status.optInt("questionCount")
    val pendingAnswers get() = status.optInt("pendingAnswers")
    val holdSeconds get() = status.optInt("holdSeconds")

    @SuppressLint("HardwareIds")
    private fun readMachineId(): String {
        val id = Settings.Secure.getString(context.contentResolver, Settings.Secure.ANDROID_ID)
        require(!id.isNullOrBlank()) { "无法读取本机标识" }
        return MessageDigest.getInstance("SHA-256").digest("quizlock-android\n$id".toByteArray())
            .joinToString("") { "%02x".format(it) }
    }

    fun timer(): GuardCycle? = status.optString("cycleId").takeIf { it.isNotEmpty() }?.let {
        GuardCycle(it, status.optInt("intervalSeconds", 300), status.optLong("appliedPolicyVersion"))
    }
    fun remainingSeconds() = status.optLong("remainingSeconds")

    internal fun save() { check(Looper.myLooper() == Looper.getMainLooper()); store.write(state) }

    private fun applySnapshot(result: JSONObject) {
        snapshot = result
        status = result.optJSONObject("status") ?: JSONObject()
        connection = result.optJSONObject("connection") ?: JSONObject()
        lastError = if (result.optBoolean("ok")) status.optString("lastError") else result.optString("error", "操作未完成")
    }

    internal fun call(op: String, fields: JSONObject = JSONObject(), done: (JSONObject) -> Unit = {}) {
        val request = JSONObject(fields.toString()).put("op", op).toString()
        worker.execute {
            val result = runCatching { JSONObject(core.call(request)) }.getOrElse {
                JSONObject().put("ok", false).put("error", it.message?.take(200) ?: "本地引擎暂不可用")
            }
            main.post { applySnapshot(result); done(result) }
        }
    }

    fun register(address: String, code: String, password: String, done: (String?) -> Unit) {
        val normalized = runCatching { ServerAddress.normalize(address) }.getOrElse { done(it.message); return }
        if (code.isBlank()) { done("请输入一次性登记凭据"); return }
        val first = !configured
        call("configure", JSONObject().put("configuration", JSONObject().put("serverUrl", normalized)
            .put("registrationCode", code.trim()).put("password", password))) { result ->
                var error = error(result)
                if (first && error == null) error = startConfiguredGuard()
                done(error)
            }
    }

    fun configureOffline(password: String, done: (String?) -> Unit) {
        call("configure", JSONObject().put("configuration", JSONObject().put("password", password))) {
            var error = error(it)
            if (error == null) error = startConfiguredGuard()
            done(error)
        }
    }
    private fun startConfiguredGuard(): String? {
        state.put("guardStarted", true); save()
        return runCatching { context.startForegroundService(Intent(context, GuardService::class.java)); null }
            .getOrElse { "配置已保存，请回到应用完成守护启动" }
    }
    fun setLicense(code: String, done: (String?) -> Unit = {}) {
        call("activate", JSONObject().put("licenseCode", code)) { done(error(it)) }
    }
    fun verifyPassword(password: String, done: (Boolean, String) -> Unit) {
        call("verifyPassword", JSONObject().put("password", password)) {
            val valid = it.optBoolean("ok") && it.optBoolean("authorized")
            done(valid, if (valid) "" else it.optString("error", "管理密码不正确"))
        }
    }
    fun changePassword(old: String, password: String, done: (String?) -> Unit) {
        call("changePassword", JSONObject().put("password", old).put("newPassword", password)) { done(error(it)) }
    }
    fun suspend(password: String, done: (String?) -> Unit = {}) {
        call("password", JSONObject().put("password", password)) {
            done(if (it.optBoolean("authorized")) error(it) else it.optString("error", "管理密码不正确"))
        }
    }
    fun enable(done: (String?) -> Unit) {
        if (!GuardPermissions.ready(context)) { done("请先授予悬浮窗权限"); return }
        call("enable") {
            val error = error(it)
            if (error == null) { state.put("guardStarted", true); save() }
            done(error)
        }
    }
    fun syncNow() { call("sync") }
    fun settings(done: (JSONObject?, String?) -> Unit) {
        call("settings") { done(it.optJSONObject("settings"), error(it)) }
    }
    fun saveSettings(password: String, settings: JSONObject, done: (String?) -> Unit) {
        call("saveSettings", JSONObject().put("password", password).put("settings", settings)) { done(error(it)) }
    }
    fun ready() { timer()?.let { call("ready", JSONObject().put("cycleId", it.id)) } }
    fun restored() {
        if (phase != "Restoring" || restorePending) return
        val cycle = timer() ?: return
        restorePending = true
        call("restored", JSONObject().put("cycleId", cycle.id)) { restorePending = false }
    }
    fun tick(permissionsReady: Boolean) {
        if (tickPending) return
        tickPending = true
        call(if (permissionsReady && state.optBoolean("guardStarted")) "tick" else "status") {
            tickPending = false
            status.optJSONArray("reminders").objects().forEach { reminder ->
                val id = reminder.getString("deliveryId")
                if (id !in displayed && GuardNotifications.reminder(context, reminder)) {
                    displayed.add(id)
                    state.put("displayedReminders", org.json.JSONArray(displayed.toList().takeLast(200)))
                    save()
                    call("displayed", JSONObject().put("deliveryId", id))
                }
            }
        }
    }
    private fun error(result: JSONObject): String? = if (result.optBoolean("ok")) null else result.optString("error", "操作未完成")
}

internal fun org.json.JSONArray?.strings(): List<String> = if (this == null) emptyList() else (0 until length()).map { getString(it) }
internal fun org.json.JSONArray?.objects(): List<JSONObject> = if (this == null) emptyList() else (0 until length()).map { getJSONObject(it) }
