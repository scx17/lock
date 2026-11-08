package cn.quizlock.android

import org.json.JSONObject
import java.time.Instant

data class AndroidRelease(
    val id: String,
    val packageName: String,
    val versionName: String,
    val versionCode: Long,
    val minSdk: Int,
    val size: Long,
    val sha256: String,
    val signerSha256: String,
    val notes: String,
    val publishedAt: String,
) {
    fun validate(expectedPackage: String) {
        require(packageName == expectedPackage && id.matches(Regex("[a-f0-9]{32}")) && versionName.isNotBlank() &&
            versionName.length <= 64 && versionCode in 1..2100000000L && minSdk > 0 && size in 1..MAX_SIZE &&
            sha256.matches(Regex("[a-f0-9]{64}")) && signerSha256.matches(Regex("[a-f0-9]{64}")) &&
            notes.toByteArray(Charsets.UTF_8).size <= 8000) { "Android 更新元数据无效" }
        Instant.parse(publishedAt)
    }
    fun json() = JSONObject().put("format", 1).put("id", id).put("packageName", packageName)
        .put("versionName", versionName).put("versionCode", versionCode).put("minSdk", minSdk)
        .put("size", size).put("sha256", sha256).put("signerSha256", signerSha256)
        .put("notes", notes).put("publishedAt", publishedAt)

    companion object {
        const val MAX_SIZE = 128L * 1024 * 1024
        fun parse(value: JSONObject, expectedPackage: String): AndroidRelease {
            val release = AndroidRelease(value.getString("id"), value.getString("packageName"),
                value.getString("versionName"), value.getLong("versionCode"), value.getInt("minSdk"),
                value.getLong("size"), value.getString("sha256"), value.getString("signerSha256"),
                value.getString("notes"), value.getString("publishedAt"))
            require(value.getInt("format") == 1) { "不支持的 Android 更新格式" }
            release.validate(expectedPackage)
            return release
        }
    }
}
