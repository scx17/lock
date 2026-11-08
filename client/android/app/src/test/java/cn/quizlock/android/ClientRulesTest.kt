package cn.quizlock.android

import org.junit.Assert.*
import org.junit.Test

class ClientRulesTest {
    @Test fun serverMustBeHttpsOrExactUsbLoopback() {
        assertEquals("https://quiz.example:8443", ServerAddress.normalize(" https://quiz.example:8443/ "))
        assertEquals("http://127.0.0.1:8765", ServerAddress.normalize("http://127.0.0.1:8765"))
        listOf("http://quiz.example", "http://127.0.0.1.evil/", "https://user:pass@quiz.example",
            "https://quiz.example/base", "https://quiz.example/?token=a", "https://quiz.example/#a",
            "file:///etc/passwd", "https://quiz.example:70000", "https://quiz.example/%2fadmin").forEach {
            assertThrows("应拒绝 $it", Exception::class.java) { ServerAddress.normalize(it) }
        }
    }

    @Test fun quizBrowserCannotNavigateToAdminOrOtherOrigins() {
        val origin = "https://quiz.example:8443"
        assertTrue(ServerAddress.allowsResource(origin, "$origin/play/token"))
        assertTrue(ServerAddress.allowsResource(origin, "$origin/api/quiz/answers"))
        assertTrue(ServerAddress.allowsResource(origin, "$origin/api/quiz/continue"))
        assertTrue(ServerAddress.allowsResource(origin, "$origin/api/client/info"))
        assertTrue(ServerAddress.allowsResource(origin, "$origin/static/katex/katex.min.js"))
        listOf("https://quiz.example/play/token", "https://other.example:8443/play/token",
            "$origin/devices", "$origin/api/device/sync", "file:///play/token", "$origin/play/token#admin",
            "$origin/static/a/../../devices", "$origin/static/%2e%2e/devices").forEach {
            assertFalse(it, ServerAddress.allowsResource(origin, it))
        }
    }

}
