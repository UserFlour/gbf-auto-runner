package io.github.userflour.gbfautorunner

import android.app.PendingIntent
import android.app.Service
import android.content.Context
import android.content.Intent
import android.os.Build
import android.os.IBinder
import androidx.core.app.NotificationCompat

/**
 * Foreground service keeping the Android process prioritized while self-host/assist workflows run.
 */
class RunnerForegroundService : Service() {

    override fun onBind(intent: Intent?): IBinder? = null

    override fun onStartCommand(intent: Intent?, flags: Int, startId: Int): Int {
        NotificationHelper.ensureChannels(this)
        val statusText = intent?.getStringExtra(EXTRA_STATUS) ?: "脚本运行中..."

        val openIntent = Intent(this, MainActivity::class.java).apply {
            this.flags = Intent.FLAG_ACTIVITY_SINGLE_TOP or Intent.FLAG_ACTIVITY_CLEAR_TOP
        }
        val pi = PendingIntent.getActivity(
            this,
            0,
            openIntent,
            PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE
        )

        val notif = NotificationCompat.Builder(this, NotificationHelper.CHANNEL_FG)
            .setSmallIcon(R.mipmap.ic_launcher)
            .setContentTitle("GBF Auto Runner")
            .setContentText(statusText)
            .setOngoing(true)
            .setOnlyAlertOnce(true)
            .setContentIntent(pi)
            .build()

        startForeground(NOTIF_ID, notif)
        return START_STICKY
    }

    companion object {
        private const val NOTIF_ID = 1001
        private const val EXTRA_STATUS = "status"

        fun startOrUpdate(context: Context, statusText: String) {
            val intent = Intent(context, RunnerForegroundService::class.java).apply {
                putExtra(EXTRA_STATUS, statusText)
            }
            try {
                if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.O) {
                    context.startForegroundService(intent)
                } else {
                    context.startService(intent)
                }
            } catch (_: Exception) {
            }
        }

        fun stop(context: Context) {
            try {
                context.stopService(Intent(context, RunnerForegroundService::class.java))
            } catch (_: Exception) {
            }
        }
    }
}
