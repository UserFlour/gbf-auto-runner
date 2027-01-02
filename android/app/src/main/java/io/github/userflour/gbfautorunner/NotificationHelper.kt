package io.github.userflour.gbfautorunner

import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.content.Context
import android.content.Intent
import android.media.RingtoneManager
import android.os.Build
import android.os.VibrationEffect
import android.os.Vibrator
import androidx.core.app.NotificationCompat

object NotificationHelper {
    const val CHANNEL_FG = "gbf_runner_foreground"
    const val CHANNEL_ALERT = "gbf_runner_alerts"
    private var alertSeq = 2000

    fun ensureChannels(context: Context) {
        if (Build.VERSION.SDK_INT < Build.VERSION_CODES.O) return
        val nm = context.getSystemService(Context.NOTIFICATION_SERVICE) as NotificationManager

        val fg = NotificationChannel(
            CHANNEL_FG,
            "脚本运行状态（常驻保活）",
            NotificationManager.IMPORTANCE_LOW
        ).apply {
            description = "显示自动自发/救援的实时进度并防止后台被系统回收"
        }
        nm.createNotificationChannel(fg)

        val alert = NotificationChannel(
            CHANNEL_ALERT,
            "脚本完成与安全提醒",
            NotificationManager.IMPORTANCE_HIGH
        ).apply {
            description = "脚本完成、熔断或触发人机验证时发出通知与震动提醒"
            enableVibration(true)
        }
        nm.createNotificationChannel(alert)
    }

    fun showAlert(context: Context, title: String, message: String) {
        ensureChannels(context)
        val openIntent = Intent(context, MainActivity::class.java).apply {
            flags = Intent.FLAG_ACTIVITY_SINGLE_TOP or Intent.FLAG_ACTIVITY_CLEAR_TOP
        }
        val pi = PendingIntent.getActivity(
            context,
            0,
            openIntent,
            PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE
        )

        val soundUri = RingtoneManager.getDefaultUri(RingtoneManager.TYPE_NOTIFICATION)
        val notif = NotificationCompat.Builder(context, CHANNEL_ALERT)
            .setSmallIcon(R.mipmap.ic_launcher)
            .setContentTitle(title.ifBlank { "GBF Auto Runner" })
            .setContentText(message)
            .setStyle(NotificationCompat.BigTextStyle().bigText(message))
            .setPriority(NotificationCompat.PRIORITY_HIGH)
            .setSound(soundUri)
            .setAutoCancel(true)
            .setContentIntent(pi)
            .build()

        val nm = context.getSystemService(Context.NOTIFICATION_SERVICE) as NotificationManager
        nm.notify(++alertSeq, notif)

        try {
            @Suppress("DEPRECATION")
            val vib = context.getSystemService(Context.VIBRATOR_SERVICE) as? Vibrator
            if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.O) {
                vib?.vibrate(VibrationEffect.createOneShot(320L, VibrationEffect.DEFAULT_AMPLITUDE))
            } else {
                @Suppress("DEPRECATION")
                vib?.vibrate(320L)
            }
        } catch (_: Exception) {
        }
    }
}
