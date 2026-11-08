package cn.quizlock.android

import org.junit.Assert.assertThrows
import org.junit.Test

class AndroidReleaseTest {
    private fun valid() = AndroidRelease("a".repeat(32), "cn.quizlock.android", "0.2.1-dev", 3, 30,
        3000, "b".repeat(64), "c".repeat(64), "更新测试", "2026-11-07T00:00:00Z")

    @Test fun acceptsValidRelease() { valid().validate("cn.quizlock.android") }

    @Test fun rejectsInvalidIdentityVersionDigestAndSize() {
        listOf(valid().copy(id = "../package"), valid().copy(packageName = "other.app"),
            valid().copy(versionCode = 0), valid().copy(versionCode = 2100000001),
            valid().copy(size = 0), valid().copy(size = AndroidRelease.MAX_SIZE + 1),
            valid().copy(sha256 = "not-a-digest"), valid().copy(signerSha256 = "C".repeat(64)),
            valid().copy(notes = "测".repeat(3000)), valid().copy(publishedAt = "invalid")).forEach {
            assertThrows(Exception::class.java) { it.validate("cn.quizlock.android") }
        }
    }
}
