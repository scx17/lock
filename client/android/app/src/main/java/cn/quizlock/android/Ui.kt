package cn.quizlock.android

import android.content.Context
import android.graphics.Color
import android.graphics.Typeface
import android.graphics.drawable.GradientDrawable
import android.text.InputType
import android.view.View
import android.widget.Button
import android.widget.EditText
import android.widget.LinearLayout
import android.widget.TextView

internal object Ui {
    val background = Color.rgb(245, 244, 239)
    val ink = Color.rgb(29, 49, 47)
    val green = Color.rgb(25, 115, 104)
    val systemBarBackground = Color.rgb(117, 117, 117)
    fun dp(context: Context, value: Int) = (value * context.resources.displayMetrics.density).toInt()
    fun column(context: Context, padding: Int = 24) = LinearLayout(context).apply {
        orientation = LinearLayout.VERTICAL
        setPadding(dp(context, padding), dp(context, padding), dp(context, padding), dp(context, padding))
        setBackgroundColor(Ui.background)
    }
    fun text(context: Context, value: String, size: Float = 16f) = TextView(context).apply {
        text = value
        textSize = size
        setTextColor(ink)
        setPadding(0, dp(context, 6), 0, dp(context, 6))
    }
    fun title(context: Context, value: String) = text(context, value, 30f).apply { setTypeface(typeface, Typeface.BOLD) }
    fun field(context: Context, hint: String, password: Boolean = false) = EditText(context).apply {
        this.hint = hint
        contentDescription = hint
        textSize = 16f
        setTextColor(ink)
        setSingleLine(true)
        inputType = if (password) InputType.TYPE_CLASS_TEXT or InputType.TYPE_TEXT_VARIATION_PASSWORD
            else InputType.TYPE_CLASS_TEXT or InputType.TYPE_TEXT_FLAG_NO_SUGGESTIONS
        minHeight = dp(context, 52)
        importantForAutofill = View.IMPORTANT_FOR_AUTOFILL_NO_EXCLUDE_DESCENDANTS
    }
    fun button(context: Context, value: String, primary: Boolean = false, action: () -> Unit) = Button(context).apply {
        text = value
        isAllCaps = false
        textSize = 15f
        minHeight = dp(context, 50)
        if (primary) {
            setTextColor(Color.WHITE)
            background = GradientDrawable().apply { setColor(green); cornerRadius = dp(context, 12).toFloat() }
        }
        layoutParams = LinearLayout.LayoutParams(-1, -2).apply { topMargin = dp(context, 8) }
        setOnClickListener { action() }
    }
}
