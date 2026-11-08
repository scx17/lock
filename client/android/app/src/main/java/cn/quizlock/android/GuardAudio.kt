package cn.quizlock.android

import android.content.Context
import android.media.AudioAttributes
import android.media.AudioFocusRequest
import android.media.AudioManager

// 与 Windows 相同，锁屏期间静音媒体，结束后恢复进入本轮前的音量。
internal class GuardAudio(context: Context, private val engine: GuardEngine) {
    private val audio = context.getSystemService(AudioManager::class.java)
    private var focus: AudioFocusRequest? = null

    fun apply(locked: Boolean) {
        if (locked) {
            if (!engine.state.has("lockMediaVolume")) {
                engine.state.put("lockMediaVolume", audio.getStreamVolume(AudioManager.STREAM_MUSIC)); engine.save()
            }
            if (focus == null) {
                val request = AudioFocusRequest.Builder(AudioManager.AUDIOFOCUS_GAIN_TRANSIENT)
                    .setAudioAttributes(AudioAttributes.Builder().setUsage(AudioAttributes.USAGE_MEDIA).setContentType(AudioAttributes.CONTENT_TYPE_SPEECH).build())
                    .setOnAudioFocusChangeListener { }.build()
                if (audio.requestAudioFocus(request) == AudioManager.AUDIOFOCUS_REQUEST_GRANTED) focus = request
            }
            if (audio.getStreamVolume(AudioManager.STREAM_MUSIC) != 0) audio.setStreamVolume(AudioManager.STREAM_MUSIC, 0, 0)
        } else {
            if (engine.state.has("lockMediaVolume")) {
                val previous = engine.state.getInt("lockMediaVolume").coerceIn(0, audio.getStreamMaxVolume(AudioManager.STREAM_MUSIC))
                audio.setStreamVolume(AudioManager.STREAM_MUSIC, previous, 0)
                engine.state.remove("lockMediaVolume"); engine.save()
            }
            abandonFocus()
        }
    }
    fun abandonFocus() { focus?.let { audio.abandonAudioFocusRequest(it) }; focus = null }
}
