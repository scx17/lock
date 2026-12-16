package cn.quizlock.android

import android.app.Activity
import android.app.Instrumentation
import android.os.Bundle
import cn.quizlock.shared.mobilecore.Clock
import cn.quizlock.shared.mobilecore.Mobilecore
import cn.quizlock.shared.mobilecore.Runtime
import org.json.JSONArray
import org.json.JSONObject
import java.io.File
import java.net.HttpURLConnection
import java.net.URI
import java.util.UUID
import java.util.concurrent.atomic.AtomicLong

/** 只在独立测试 APK 中使用可控时钟；不修改实际绑定、题库或周期。 */
class SmokeInstrumentation : Instrumentation() {
    private lateinit var arguments: Bundle
    override fun onCreate(arguments: Bundle?) { this.arguments = arguments ?: Bundle(); start() }
    override fun onStart() {
        val result = Bundle()
        val directory = File(targetContext.noBackupFilesDir, "parity-test-${UUID.randomUUID()}").apply { mkdirs() }
        var runtime: Runtime? = null
        try {
            val ticks = AtomicLong(0)
            val calendar = System.currentTimeMillis()
            val clock = object : Clock {
                override fun uptimeNanos() = ticks.get()
                override fun nowMillis() = calendar + ticks.get() / 1_000_000
                override fun bootID() = "isolated-android-parity"
            }
            runtime = Mobilecore.newRuntime(directory.absolutePath, arguments.getString("machineId")!!, "parity-test", "", clock)
            val core = runtime
            fun call(op: String, fields: JSONObject = JSONObject()): JSONObject {
                val reply = JSONObject(core.call(fields.put("op", op).toString()))
                check(reply.getBoolean("ok")) { reply.optString("error") }
                return reply
            }
            fun status() = call("status").getJSONObject("status")
            fun advance(seconds: Long) { ticks.addAndGet(seconds * 1_000_000_000); call("tick") }
            fun api(path: String, body: JSONObject? = null): JSONObject {
                val reply = call("status")
                val connection = URI(reply.getString("endpoint") + path).toURL().openConnection() as HttpURLConnection
                try {
                    connection.setRequestProperty("Authorization", "Bearer " + reply.getJSONObject("status").optString("token"))
                    connection.connectTimeout = 5000; connection.readTimeout = 5000
                    if (body != null) {
                        connection.requestMethod = "POST"; connection.doOutput = true
                        connection.setRequestProperty("Content-Type", "application/json")
                        connection.outputStream.use { it.write(body.toString().toByteArray()) }
                    }
                    check(connection.responseCode == 200)
                    return JSONObject(connection.inputStream.bufferedReader().use { it.readText() })
                } finally { connection.disconnect() }
            }
            val fixtures = JSONArray(context.assets.open("questions.json").bufferedReader().use { it.readText() }).objects().associateBy { it.getString("id") }
            fun correct() {
                val view = api("/api/quiz/current")
                val question = view.getJSONObject("question")
                val answer = fixtures.getValue(question.getString("id")).getJSONObject("answer")
                val body = JSONObject().put("requestId", UUID.randomUUID().toString()).put("assignmentId", view.getString("assignmentId"))
                answer.optJSONArray("choiceIds")?.let { body.put("choiceIds", it) }
                answer.optJSONArray("blanks")?.let { blanks -> body.put("blanks", JSONArray((0 until blanks.length()).map { blanks.getJSONArray(it).getString(0) })) }
                api("/api/quiz/answers", body)
            }
            fun finishRound() {
                val cycle = status().getString("cycleId")
                check(status().getString("phase") == "StartingQuiz")
                call("ready", JSONObject().put("cycleId", cycle))
                check(status().getString("phase") == "Locked")
                api("/api/quiz/current")
                advance(30)
                correct()
                check(status().getString("phase") == "Restoring")
                call("restored", JSONObject().put("cycleId", cycle)); call("tick")
            }
            call("configure", JSONObject().put("configuration", JSONObject().put("password", "test-only-123456")))
            call("activate", JSONObject().put("licenseCode", arguments.getString("licenseCode")))
            call("enable"); call("tick")
            check(status().getInt("questionCount") == 8)
            advance(299); check(status().getLong("remainingSeconds") == 1L)
            advance(1)
            val wrongView = api("/api/quiz/current")
            val wrong = api("/api/quiz/answers", JSONObject().put("requestId", "wrong-once").put("assignmentId", wrongView.getString("assignmentId")).put("choiceIds", JSONArray().put("INVALID")))
            check(!wrong.optBoolean("passed"))
            check(wrong.getJSONObject("question").getString("id") != wrongView.getJSONObject("question").getString("id"))
            finishRound()
            check(status().getInt("intervalSeconds") == 600)
            advance(status().getLong("remainingSeconds")); finishRound()
            check(status().getInt("intervalSeconds") == 600)
            advance(300)
            check(status().getString("reason") == "rest")
            val rest = api("/api/quiz/current")
            check(rest.getBoolean("lockOnly") && !rest.has("question") && rest.getInt("holdSeconds") == 1800)
            val restCycle = status().getString("cycleId")
            advance(1799); check(status().getString("phase") != "Restoring")
            advance(1); check(status().getString("phase") == "Restoring")
            call("restored", JSONObject().put("cycleId", restCycle))
            check(status().getLong("remainingSeconds") == 300L)
            check(!call("verifyPassword", JSONObject().put("password", "wrong-password")).getBoolean("authorized"))
            check(status().getString("mode") == "enabled")
            check(call("password", JSONObject().put("password", "test-only-123456")).getBoolean("authorized"))
            call("restored", JSONObject().put("cycleId", status().getString("cycleId")))
            check(status().getString("mode") == "suspended")
            call("enable"); call("tick")
            check(status().getString("mode") == "enabled")
            result.putString("result", "PASS")
            result.putString("checks", "真实JNI、离线四类题库、错题换题、30秒停留、5分钟出题、一次性奖励、使用10分钟加奖励后休息30分钟、暂停出题计时、密码停用、免密启用")
            finish(Activity.RESULT_OK, result)
        } catch (error: Throwable) {
            result.putString("result", "FAIL"); result.putString("error", error.stackTraceToString()); finish(Activity.RESULT_CANCELED, result)
        } finally { runtime?.close(); directory.deleteRecursively() }
    }
}
