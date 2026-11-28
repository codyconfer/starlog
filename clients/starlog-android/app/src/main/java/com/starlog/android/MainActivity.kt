package com.starlog.android

import android.app.Activity
import android.os.Bundle
import android.widget.TextView

class MainActivity : Activity() {
    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        val welcome = TextView(this).apply {
            text = "Starlog"
            textSize = 28f
            setPadding(32, 48, 32, 48)
        }
        setContentView(welcome)
    }
}
