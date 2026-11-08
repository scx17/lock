package cn.quizlock.android

import android.app.Activity
import android.app.AlertDialog
import android.text.InputType
import android.view.View
import android.widget.AdapterView
import android.widget.ArrayAdapter
import android.widget.CheckBox
import android.widget.ScrollView
import android.widget.Spinner
import org.json.JSONArray
import org.json.JSONObject

internal object LocalSettingsDialog {
    private data class Choice(val id: Long, val label: String) { override fun toString() = label }

    fun show(activity: Activity, engine: GuardEngine, password: String, show: (AlertDialog) -> Unit) {
        engine.settings { settings, error ->
            if (activity.isFinishing || activity.isDestroyed) return@settings
            if (settings == null) { AlertDialog.Builder(activity).setMessage(error).setPositiveButton("关闭", null).show(); return@settings }
            val content = Ui.column(activity)
            content.addView(Ui.text(activity, "与 Windows 使用相同规则，修改下一周期生效，不重置当前计时。"))
            val local = CheckBox(activity).apply { text = "使用本机设置（优先于后台）"; isChecked = settings.optBoolean("useLocal") }
            content.addView(local)
            val policy = settings.getJSONObject("policy")
            val scope = policy.optJSONArray("questionScopes")?.optJSONObject(0) ?: JSONObject()
            val interval = Ui.field(activity, "锁屏间隔（秒，30～86400）").apply {
                inputType = InputType.TYPE_CLASS_NUMBER; setText(String.format(java.util.Locale.ROOT, "%d", policy.optInt("intervalSeconds", 300)))
            }
            content.addView(interval)
            fun spinner(title: String): Spinner = Spinner(activity).also { content.addView(Ui.text(activity, title)); content.addView(it) }
            val grade = spinner("年级")
            val subject = spinner("科目")
            val semester = spinner("上下册")
            val book = spinner("教材／题库目录")
            val mode = spinner("课次范围")
            val from = spinner("起始课次")
            val to = spinner("结束课次")
            val message = Ui.text(activity, "题库暂无教材目录时，可按年级和科目筛选。", 14f)
            content.addView(message)
            fun selected(input: Spinner) = (input.selectedItem as? Choice)?.id ?: 0
            fun fill(input: Spinner, choices: List<Choice>, value: Long = 0) {
                input.adapter = ArrayAdapter(activity, android.R.layout.simple_spinner_item, choices).apply {
                    setDropDownViewResource(android.R.layout.simple_spinner_dropdown_item)
                }
                input.setSelection(choices.indexOfFirst { it.id == value }.coerceAtLeast(0))
            }
            fill(grade, listOf(Choice(0, "不限年级")) + (2..6).map { Choice(it.toLong(), "${it}年级") }, scope.optJSONArray("grades")?.optLong(0) ?: 0)
            fill(subject, listOf(Choice(0, "不限科目"), Choice(1, "语文"), Choice(2, "数学"), Choice(3, "英语"), Choice(10, "科学"), Choice(11, "道德与法治")), scope.optJSONArray("subjectIds")?.optLong(0) ?: 0)
            fill(semester, listOf(Choice(0, "不限册次"), Choice(1, "上册"), Choice(2, "下册")), when (scope.optJSONArray("semesters")?.optString(0)) { "upper" -> 1; "lower" -> 2; else -> 0 })
            val range = scope.optJSONObject("lessonRange")
            fill(mode, listOf(Choice(0, "不限课次"), Choice(1, "单课"), Choice(2, "课程范围（含首尾）")), if (range == null) 0 else if (range.optLong("fromLessonId") == range.optLong("toLessonId")) 1 else 2)
            val books = settings.optJSONArray("books").objects()
            val lessons = settings.optJSONArray("lessons").objects()
            fun updateLessons(first: Long = 0, last: Long = 0) {
                val choices = lessons.filter { it.optLong("textbookId") == selected(book) }.map {
                    Choice(it.getLong("id"), "${it.optInt("position")}. ${it.getString("name")}")
                }
                fill(from, listOf(Choice(0, "请选择课次")) + choices, first)
                fill(to, listOf(Choice(0, "请选择课次")) + choices, last)
            }
            fun updateBooks(value: Long = 0) {
                val filtered = books.filter {
                    (selected(grade) == 0L || it.optLong("grade") == selected(grade)) &&
                        (selected(subject) == 0L || it.optLong("subjectId") == selected(subject)) &&
                        (selected(semester) == 0L || it.optString("semester") == if (selected(semester) == 1L) "upper" else "lower")
                }.map { Choice(it.getLong("id"), "${it.optInt("grade")}年级 · ${it.optString("edition")}") }
                fill(book, listOf(Choice(0, "不限教材")) + filtered, value)
                updateLessons(range?.optLong("fromLessonId") ?: 0, range?.optLong("toLessonId") ?: 0)
            }
            updateBooks(range?.optLong("textbookId") ?: scope.optJSONArray("textbookIds")?.optLong(0) ?: 0)
            fun enabled() {
                val active = local.isChecked
                listOf(interval, grade, subject, semester, book, mode).forEach { it.isEnabled = active }
                from.isEnabled = active && selected(mode) != 0L
                to.isEnabled = active && selected(mode) == 2L
            }
            fun changed(input: Spinner, action: () -> Unit) {
                var previous = input.selectedItemPosition
                input.onItemSelectedListener = object : AdapterView.OnItemSelectedListener {
                    override fun onItemSelected(parent: AdapterView<*>?, view: View?, position: Int, id: Long) {
                        if (position != previous) { previous = position; action() }
                    }
                    override fun onNothingSelected(parent: AdapterView<*>?) = Unit
                }
            }
            changed(grade) { updateBooks() }; changed(subject) { updateBooks() }; changed(semester) { updateBooks() }
            changed(book) { updateLessons(); enabled() }; changed(mode) { enabled() }
            local.setOnCheckedChangeListener { _, _ -> enabled() }
            enabled()
            val dialog = AlertDialog.Builder(activity).setTitle("锁屏间隔与选题范围")
                .setView(ScrollView(activity).apply { addView(content) }).setNegativeButton("关闭", null)
                .setPositiveButton("保存，下轮生效", null).create()
            dialog.setOnShowListener {
                dialog.getButton(AlertDialog.BUTTON_POSITIVE).setOnClickListener {
                    val seconds = interval.text.toString().toIntOrNull()
                    if (seconds == null || seconds !in 30..86400) { message.setText(R.string.interval_validation); return@setOnClickListener }
                    val selectedScope = JSONObject()
                    if (selected(grade) != 0L) selectedScope.put("grades", JSONArray().put(selected(grade)))
                    if (selected(subject) != 0L) selectedScope.put("subjectIds", JSONArray().put(selected(subject)))
                    if (selected(semester) != 0L) selectedScope.put("semesters", JSONArray().put(if (selected(semester) == 1L) "upper" else "lower"))
                    if (selected(book) != 0L) selectedScope.put("textbookIds", JSONArray().put(selected(book)))
                    if (local.isChecked && selected(mode) != 0L) {
                        if (selected(book) == 0L || selected(from) == 0L || (selected(mode) == 2L && selected(to) == 0L)) { message.text = "请选择教材和完整课次范围"; return@setOnClickListener }
                        selectedScope.put("lessonRange", JSONObject().put("textbookId", selected(book)).put("fromLessonId", selected(from))
                            .put("toLessonId", if (selected(mode) == 1L) selected(from) else selected(to)))
                    }
                    val input = JSONObject().put("useLocal", local.isChecked).put("policy", JSONObject().put("intervalSeconds", seconds).put("questionScopes", JSONArray().put(selectedScope)))
                    dialog.getButton(AlertDialog.BUTTON_POSITIVE).isEnabled = false
                    engine.saveSettings(password, input) { saveError ->
                        if (dialog.isShowing) {
                            message.text = saveError ?: "已保存，下一周期生效；当前计时保持。"
                            dialog.getButton(AlertDialog.BUTTON_POSITIVE).isEnabled = true
                        }
                    }
                }
            }
            show(dialog)
        }
    }
}
