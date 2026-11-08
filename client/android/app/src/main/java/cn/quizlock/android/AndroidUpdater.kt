package cn.quizlock.android

import android.content.Context
import android.content.Intent
import android.content.ClipData
import android.content.ComponentName
import androidx.core.content.FileProvider
import android.content.pm.PackageManager
import android.os.Build
import android.os.Handler
import android.os.Looper
import android.os.SystemClock
import org.json.JSONObject
import java.io.File
import java.lang.ref.WeakReference
import java.security.MessageDigest
import java.time.Instant
import java.time.Duration
import java.util.concurrent.Executors
import java.util.concurrent.atomic.AtomicBoolean

class AndroidUpdater(private val context: Context, private val engine: GuardEngine) {
    private val main = Handler(Looper.getMainLooper())
    private val worker = Executors.newSingleThreadExecutor()
    private val directory = File(context.cacheDir, "updates").apply { mkdirs() }
    private val record = engine.state.optJSONObject("androidUpdate") ?: JSONObject()
    private var checking = false
    private var preparing = false
    private var lastCheck = -60_000L
    private var activeActivity: WeakReference<UpdateActivity>? = null
    var downloadedBytes = 0L
        private set
    var downloading = false
        private set
    var release: AndroidRelease? = record.optJSONObject("release")?.let {
        runCatching { AndroidRelease.parse(it, context.packageName) }.getOrNull()
    }
        private set
    val phase get() = record.optString("phase", "idle")
    val error get() = record.optString("error")
    val busy get() = checking || downloading || preparing || phase in setOf("preparing", "installing")
    val currentVersion get() = installed().versionName ?: BuildConfig.VERSION_NAME
    val currentCode get() = installed().longVersionCode
    val operationInFlight get() = checking || downloading || preparing

    init {
        if (phase == "downloading") setPhase("error", "上次下载已中断，请重新下载")
        if (phase == "preparing") setPhase("ready", "上次安装准备已中断，请重新确认")
        if (phase == "ready" && release?.let { apk(it).isFile } != true) setPhase("available", "缓存已清理，请重新下载")
        reconcileInstalled()
    }

    @Suppress("DEPRECATION")
    private fun installed() = context.packageManager.getPackageInfo(context.packageName, PackageManager.GET_SIGNING_CERTIFICATES)

    private fun apk(release: AndroidRelease) = File(directory, release.id + ".apk")
    private fun partial() = File(directory, "download.part")
    private fun api() = DeviceApi(engine.server, engine.deviceToken)
    private fun save() {
        if (release == null) record.remove("release") else record.put("release", release!!.json())
        engine.state.put("androidUpdate", record)
        engine.save()
    }
    private fun setPhase(value: String, message: String = "") {
        record.put("phase", value).put("error", message)
        save()
    }
    private fun cleanFiles(keep: String? = null) {
        directory.listFiles()?.filter { it.name.matches(Regex("[a-f0-9]{32}\\.apk|download\\.part")) && it.name != keep }
            ?.forEach { it.delete() }
    }

    fun tick() {
        val started = record.optString("installStartedAt")
        if (phase in setOf("preparing", "installing") && started.isNotEmpty() &&
            runCatching { Duration.between(Instant.parse(started), Instant.now()).toMinutes() >= 15 }.getOrDefault(true)) {
            setPhase("ready", "系统安装等待超时，请重新确认")
        }
        if (engine.bound && !busy && phase != "ready" && SystemClock.elapsedRealtime() - lastCheck >= 60_000) check()
    }

    fun check() {
        if (!engine.bound || busy) return
        checking = true
        lastCheck = SystemClock.elapsedRealtime()
        val api = api()
        worker.execute {
            val result = runCatching {
                api.request("/api/device/android-update").optJSONObject("release")?.let { AndroidRelease.parse(it, context.packageName) }
            }
            main.post {
                checking = false
                result.fold({ candidate ->
                    record.put("lastChecked", Instant.now().toString())
                    if (candidate == null || candidate.versionCode <= currentCode) {
                        release = null
                        cleanFiles()
                        setPhase(if (phase == "installed") "installed" else "idle")
                    } else if (candidate.minSdk > Build.VERSION.SDK_INT) {
                        release = candidate
                        setPhase("error", "新版本需要更高的 Android 系统版本")
                    } else if (candidate.id != release?.id) {
                        release = candidate
                        cleanFiles()
                        setPhase("available")
                    } else {
                        record.put("error", "")
                        save()
                    }
                    if (release != null && phase == "available" && record.optString("notifiedId") != release!!.id &&
                        GuardNotifications.updateAvailable(context, release!!.versionName)) {
                        record.put("notifiedId", release!!.id)
                        save()
                    }
                }, { record.put("error", message(it)); save() })
            }
        }
    }

    private fun authorize(password: String, id: String, done: (String?) -> Unit, action: () -> Unit) {
        engine.verifyPassword(password) { valid, message ->
            if (!valid) { done(message); return@verifyPassword }
            if (release?.id != id || release!!.versionCode <= currentCode) {
                done("可用版本已变化，请重新检查更新"); return@verifyPassword
            }
            runCatching(action).fold({ done(null) }, { done(this.message(it)) })
        }
    }

    fun requestDownload(password: String, id: String, done: (String?) -> Unit) = authorize(password, id, done) {
        check(!busy) { "当前更新操作尚未完成" }
        check(release!!.minSdk <= Build.VERSION.SDK_INT) { "新版本需要更高的 Android 系统版本" }
        downloadedBytes = 0
        setPhase("downloading")
        try {
            context.startForegroundService(Intent(context, UpdateDownloadService::class.java))
        } catch (error: Exception) {
            setPhase("error", message(error))
            throw error
        }
    }

    fun performDownload(done: () -> Unit): AtomicBoolean? {
        if (downloading) return null
        val candidate = release
        if (phase != "downloading" || candidate == null) { done(); return null }
        val api = api()
        downloading = true
        val cancelled = AtomicBoolean(false)
        worker.execute {
            val result = runCatching {
                partial().delete()
                api.download(candidate, partial(), cancelled) { bytes -> main.post { downloadedBytes = bytes } }
                validateArchive(partial(), candidate)
                check(!cancelled.get()) { "下载已中断，请重试" }
                check(partial().renameTo(apk(candidate))) { "无法保存已下载的安装包" }
            }
            main.post {
                downloading = false
                result.fold({ setPhase("ready") }, { partial().delete(); setPhase("error", message(it)) })
                done()
            }
        }
        return cancelled
    }

    @Suppress("DEPRECATION")
    internal fun validateArchive(file: File, candidate: AndroidRelease) {
        require(file.isFile && file.length() == candidate.size) { "更新包大小校验失败" }
        val digest = MessageDigest.getInstance("SHA-256")
        file.inputStream().use { input ->
            val buffer = ByteArray(64 * 1024)
            while (true) {
                val count = input.read(buffer)
                if (count < 0) break
                digest.update(buffer, 0, count)
            }
        }
        require(hex(digest.digest()) == candidate.sha256) { "更新包摘要校验失败" }
        val info = context.packageManager.getPackageArchiveInfo(file.absolutePath, PackageManager.GET_SIGNING_CERTIFICATES)
            ?: error("无法读取 APK，请重新下载")
        require(info.packageName == context.packageName && info.packageName == candidate.packageName &&
            info.versionName == candidate.versionName && info.longVersionCode == candidate.versionCode &&
            info.longVersionCode > currentCode && info.applicationInfo!!.minSdkVersion <= Build.VERSION.SDK_INT) {
            "APK 包名、版本或系统要求不匹配"
        }
        val signers = info.signingInfo?.apkContentsSigners ?: error("APK 缺少签名证书")
        val currentSigners = installed().signingInfo?.apkContentsSigners ?: error("无法读取当前应用签名")
        require(signers.size == 1 && currentSigners.size == 1) { "更新包签名证书数量无效" }
        val signer = hex(MessageDigest.getInstance("SHA-256").digest(signers[0].toByteArray()))
        val currentSigner = hex(MessageDigest.getInstance("SHA-256").digest(currentSigners[0].toByteArray()))
        require(signer == candidate.signerSha256 && signer == currentSigner) { "更新包签名与当前应用不一致，拒绝安装" }
    }

    fun bind(activity: UpdateActivity) {
        activeActivity = WeakReference(activity)
        reconcileInstalled()
    }

    fun unbind(activity: UpdateActivity) {
        if (activeActivity?.get() === activity) activeActivity = null
    }

    fun requestInstall(password: String, id: String, activity: UpdateActivity, done: (String?) -> Unit) = authorize(password, id, done) {
        check(!engine.locked) { "请先完成本轮答题或由家长解锁后安装" }
        check(!operationInFlight) { "当前更新操作尚未完成" }
        check(phase in setOf("ready", "error", "installing")) { "请先下载并校验安装包" }
        if (!context.packageManager.canRequestPackageInstalls()) {
            activity.openInstallPermission()
            return@authorize
        }
        val candidate = release!!
        preparing = true
        record.put("installStartedAt", Instant.now().toString())
        setPhase("preparing")
        worker.execute {
            val result = runCatching { validateArchive(apk(candidate), candidate) }
            main.post {
                preparing = false
                result.fold({
                    if (engine.locked || activeActivity?.get() !== activity || activity.isDestroyed || activity.isFinishing) {
                        setPhase("ready", "请在答题结束后打开版本更新，再次确认安装")
                    } else runCatching {
                        val uri = FileProvider.getUriForFile(context, context.packageName + ".updates", apk(candidate))
                        val intent = Intent(Intent.ACTION_VIEW).setDataAndType(uri, "application/vnd.android.package-archive")
                            .addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION)
                            .apply { clipData = ClipData.newRawUri("客户端更新", uri) }
                        val resolver = context.packageManager.resolveActivity(intent, PackageManager.MATCH_SYSTEM_ONLY)
                            ?: error("没有找到系统 APK 安装程序")
                        intent.component = ComponentName(resolver.activityInfo.packageName, resolver.activityInfo.name)
                        setPhase("installing")
                        activity.launchSystemInstaller(intent)
                    }.onFailure { setPhase("ready", message(it)) }
                }, {
                    apk(candidate).delete()
                    setPhase("error", message(it))
                })
            }
        }
    }

    fun installerReturned() {
        reconcileInstalled()
        if (phase == "installing") setPhase("ready", "安装取消或尚未完成，可以重新确认")
    }

    fun reconcileInstalled() {
        val candidate = release ?: return
        if (currentCode >= candidate.versionCode) {
            record.put("installedVersion", currentVersion)
            record.remove("installStartedAt")
            release = null
            cleanFiles()
            setPhase("installed")
        }
    }

    private fun hex(bytes: ByteArray) = bytes.joinToString("") { "%02x".format(it) }
    private fun message(error: Throwable) = if (error is java.io.IOException) "网络或存储异常，请检查后重试；原客户端保持运行"
        else error.message?.take(300) ?: "更新操作未完成，请重试"
}
