package cn.quizlock.android

import java.net.URI

object ServerAddress {
    fun normalize(value: String): String {
        val uri = URI(value.trim())
        require(uri.host != null && uri.rawUserInfo == null && uri.rawQuery == null && uri.rawFragment == null) {
            "请输入完整的服务器地址"
        }
        require(uri.rawPath.isNullOrEmpty() || uri.rawPath == "/") { "服务器地址不能包含路径" }
        require(uri.scheme == "https" || (uri.scheme == "http" && uri.host == "127.0.0.1")) {
            "远程服务器必须使用 HTTPS；USB 调试可用 http://127.0.0.1:8765"
        }
        require(uri.port == -1 || uri.port in 1..65535) { "服务器端口无效" }
        return URI(uri.scheme, null, uri.host.lowercase(), uri.port, null, null, null).toASCIIString()
    }

    fun allowsResource(base: String, value: String): Boolean = runCatching {
        val origin = URI(base)
        val target = URI(value)
        origin.scheme == target.scheme && origin.host == target.host && origin.port == target.port &&
            target.rawUserInfo == null && target.rawFragment == null && target.rawPath == target.normalize().rawPath &&
            !target.rawPath.contains('%') &&
            (target.rawPath.startsWith("/static/") || target.rawPath.startsWith("/play/") ||
                target.rawPath == "/api/quiz/current" || target.rawPath == "/api/quiz/answers" ||
                target.rawPath == "/api/quiz/continue" || target.rawPath == "/api/client/info")
    }.getOrDefault(false)
}
