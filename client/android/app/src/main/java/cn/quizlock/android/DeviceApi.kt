package cn.quizlock.android

import org.json.JSONObject
import java.net.HttpURLConnection
import java.net.URI
import java.io.ByteArrayOutputStream
import java.io.File
import java.io.FileOutputStream
import java.security.MessageDigest
import java.util.concurrent.atomic.AtomicBoolean

class ApiException(val status: Int, message: String) : Exception(message)

class DeviceApi(private val server: String, private val token: String = "") {
    fun download(release: AndroidRelease, destination: File, cancelled: AtomicBoolean, progress: (Long) -> Unit) {
        val connection = URI(server + "/api/device/android-update/" + release.id + "/package").toURL().openConnection() as HttpURLConnection
        try {
            connection.connectTimeout = 10000
            connection.readTimeout = 15000
            connection.instanceFollowRedirects = false
            connection.useCaches = false
            connection.setRequestProperty("Authorization", "Bearer $token")
            require(connection.responseCode == 200) { "更新包已撤回或暂时无法下载，请重新检查" }
            require(connection.contentLengthLong == -1L || connection.contentLengthLong == release.size) { "更新包大小不一致" }
            val digest = MessageDigest.getInstance("SHA-256")
            var total = 0L
            var lastProgress = 0L
            val deadline = android.os.SystemClock.elapsedRealtime() + 15 * 60 * 1000L
            connection.inputStream.use { input ->
                FileOutputStream(destination).use { output ->
                    val buffer = ByteArray(64 * 1024)
                    while (true) {
                        check(!cancelled.get()) { "下载已中断，请重试" }
                        check(android.os.SystemClock.elapsedRealtime() <= deadline) { "下载超时，请重试" }
                        val count = input.read(buffer)
                        if (count < 0) break
                        total += count
                        require(total <= release.size) { "更新包超过声明大小" }
                        digest.update(buffer, 0, count)
                        output.write(buffer, 0, count)
                        val now = android.os.SystemClock.elapsedRealtime()
                        if (now - lastProgress >= 250) { lastProgress = now; progress(total) }
                    }
                    output.fd.sync()
                }
            }
            require(total == release.size && digest.digest().joinToString("") { "%02x".format(it) } == release.sha256) {
                "更新包摘要或大小校验失败，原客户端保持运行"
            }
            progress(total)
        } finally {
            connection.disconnect()
        }
    }

    fun request(path: String, body: JSONObject? = null): JSONObject {
        require(path.startsWith("/api/device/") && !path.contains(".."))
        val connection = URI(server + path).toURL().openConnection() as HttpURLConnection
        try {
            connection.connectTimeout = 8000
            connection.readTimeout = 8000
            connection.instanceFollowRedirects = false
            connection.useCaches = false
            connection.setRequestProperty("Accept", "application/json")
            if (token.isNotEmpty()) connection.setRequestProperty("Authorization", "Bearer $token")
            if (body != null) {
                connection.requestMethod = "POST"
                connection.doOutput = true
                connection.setRequestProperty("Content-Type", "application/json; charset=utf-8")
                connection.outputStream.use { it.write(body.toString().toByteArray(Charsets.UTF_8)) }
            }
            val status = connection.responseCode
            val stream = if (status == 200) connection.inputStream else connection.errorStream
            val raw = stream?.use {
                val buffer = ByteArray(8192)
                val output = ByteArrayOutputStream()
                while (output.size() <= 2 * 1024 * 1024) {
                    val count = it.read(buffer)
                    if (count < 0) break
                    output.write(buffer, 0, count)
                }
                output.toByteArray()
            } ?: byteArrayOf()
            require(raw.size <= 2 * 1024 * 1024) { "服务器响应过大" }
            val data = runCatching { JSONObject(String(raw, Charsets.UTF_8)) }.getOrNull()
            if (status != 200) throw ApiException(status, data?.optString("error")?.take(300) ?: "服务器返回 HTTP $status")
            return data ?: error("服务器响应格式无效")
        } finally {
            connection.disconnect()
        }
    }
}
