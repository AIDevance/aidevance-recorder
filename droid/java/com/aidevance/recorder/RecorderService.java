// The work that goes on with the screen off (LOGIC §5): a recording, and the text made after it. While this service lives
// Android neither silences the microphone nor freezes the program, and its notification has the clock and the buttons, on the
// locked screen too.
package com.aidevance.recorder;

import android.app.Notification;
import android.app.NotificationManager;
import android.app.PendingIntent;
import android.app.Service;
import android.content.Context;
import android.content.Intent;
import android.os.Build;
import android.os.IBinder;
import android.os.PowerManager;

public final class RecorderService extends Service {
    private static final int ID = 1;
    // ServiceInfo.FOREGROUND_SERVICE_TYPE_MICROPHONE (API 30), _SPECIAL_USE (API 34)
    private static final int TYPE_MICROPHONE = 1 << 7;
    private static final int TYPE_SPECIAL_USE = 1 << 30;
    private static volatile RecorderService running;
    private static volatile boolean wanted; // the work was not called off while Android was starting the service

    private PowerManager.WakeLock awake;
    private boolean mic; // the service was started for a recording

    static boolean up() {
        return running != null;
    }

    static void want() {
        wanted = true;
    }

    static void over(Context ctx) {
        wanted = false;
        if (running == null) return; // one that is being started must say its notification first: it ends itself then
        ctx.stopService(new Intent(ctx, RecorderService.class));
    }

    static void show(String what) {
        RecorderService s = running;
        if (s != null) {
            s.say(what);
        }
    }

    // say - see Bridge.work.
    private void say(String what) {
        String[] p = what.split("\n", 4);
        long clock = Long.parseLong(p[2]);
        boolean recording = p[3].contains("=stop");
        Context ctx = getApplicationContext();
        Intent open = getPackageManager().getLaunchIntentForPackage(getPackageName());
        PendingIntent tap = PendingIntent.getActivity(ctx, 0, open, PendingIntent.FLAG_UPDATE_CURRENT | PendingIntent.FLAG_IMMUTABLE);
        Notification.Builder b = new Notification.Builder(ctx, Bridge.CHANNEL)
                .setContentTitle(p[0])
                .setContentText(p[1])
                .setSmallIcon(Bridge.smallIcon(ctx))
                .setColor(0xffc42b1c)
                .setContentIntent(tap)
                .setOnlyAlertOnce(true)
                .setVisibility(Notification.VISIBILITY_PUBLIC)
                .setCategory(Notification.CATEGORY_SERVICE)
                .setOngoing(true);
        if (clock >= 0) {
            b.setUsesChronometer(true).setShowWhen(true).setWhen(System.currentTimeMillis() - clock * 1000);
        } else {
            b.setShowWhen(false);
        }
        if (Build.VERSION.SDK_INT >= 31) {
            b.setForegroundServiceBehavior(Notification.FOREGROUND_SERVICE_IMMEDIATE);
        }
        int n = 0;
        for (String one : p[3].split(",")) {
            int eq = one.indexOf('=');
            if (eq < 0) continue;
            Intent i = new Intent(ctx, ActReceiver.class);
            i.putExtra("do", one.substring(eq + 1));
            PendingIntent pi = PendingIntent.getBroadcast(ctx, ++n, i, PendingIntent.FLAG_UPDATE_CURRENT | PendingIntent.FLAG_IMMUTABLE);
            b.addAction(new Notification.Action.Builder((android.graphics.drawable.Icon) null, one.substring(0, eq), pi).build());
        }
        try {
            if (running == null || recording != mic) { // Android is told what the service is for
                mic = recording;
                if (Build.VERSION.SDK_INT >= 34) {
                    startForeground(ID, b.build(), recording ? TYPE_MICROPHONE : TYPE_SPECIAL_USE);
                } else if (Build.VERSION.SDK_INT >= 30 && recording) {
                    startForeground(ID, b.build(), TYPE_MICROPHONE);
                } else {
                    startForeground(ID, b.build());
                }
            } else {
                ((NotificationManager) getSystemService(Context.NOTIFICATION_SERVICE)).notify(ID, b.build());
            }
        } catch (Throwable t) {
            Bridge.failed(t);
        }
    }

    @Override public int onStartCommand(Intent intent, int flags, int startId) {
        Bridge.channel(getApplicationContext());
        String what = intent == null ? null : intent.getStringExtra("what");
        if (what == null) {
            stopSelf();
            return START_NOT_STICKY;
        }
        say(what);
        running = this;
        if (awake == null) {
            awake = ((PowerManager) getSystemService(Context.POWER_SERVICE)).newWakeLock(PowerManager.PARTIAL_WAKE_LOCK, "aidevance:recorder");
            awake.setReferenceCounted(false);
            awake.acquire();
        }
        if (!wanted) stopSelf();
        return START_NOT_STICKY;
    }

    @Override public void onDestroy() {
        running = null;
        if (awake != null) {
            awake.release();
        }
        super.onDestroy();
    }

    @Override public IBinder onBind(Intent intent) {
        return null;
    }
}
