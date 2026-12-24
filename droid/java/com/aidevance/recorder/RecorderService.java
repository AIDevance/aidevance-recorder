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
    private static final int TYPE_MEDIA_PROJECTION = 1 << 5; // API 29
    private static final int TYPE_SPECIAL_USE = 1 << 30;
    private static volatile RecorderService running;
    private static volatile boolean wanted; // the work was not called off while Android was starting the service

    private PowerManager.WakeLock awake;
    private int types; // what Android was told the service is for
    private boolean asked; // the phone's sound was allowed a moment ago
    private android.media.projection.MediaProjection projection; // the right to the phone's sound, for one recording
    private PhoneSound sound;
    private static volatile boolean recording;

    static boolean recording() {
        return recording;
    }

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
        boolean rec = p[3].contains("=stop");
        Context ctx = getApplicationContext();
        Intent open = getPackageManager().getLaunchIntentForPackage(getPackageName());
        PendingIntent tap = PendingIntent.getActivity(ctx, 0, open, PendingIntent.FLAG_UPDATE_CURRENT | PendingIntent.FLAG_IMMUTABLE);
        Notification.Builder b = new Notification.Builder(ctx, Bridge.CHANNEL)
                .setContentTitle(p[0])
                .setContentText(p[1])
                .setSmallIcon(Bridge.smallIcon(ctx))
                .setColor(rec ? 0xff1f8f3c : 0xffff8600)
                .setContentIntent(tap)
                .setOnlyAlertOnce(true)
                .setVisibility(Notification.VISIBILITY_PUBLIC)
                .setCategory(Notification.CATEGORY_SERVICE)
                .setOngoing(true);
        // Android 16 and newer: a «live» notification - open at once on the locked screen, its clock in the status bar
        android.os.Bundle live = new android.os.Bundle();
        live.putBoolean("android.requestPromotedOngoing", true); // Notification.EXTRA_REQUEST_PROMOTED_ONGOING
        b.addExtras(live);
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
            int want = rec || asked || projection != null ? TYPE_MICROPHONE : TYPE_SPECIAL_USE;
            if (asked || projection != null) {
                want |= TYPE_MEDIA_PROJECTION;
            }
            if (running == null || want != types) { // Android is told what the service is for
                types = want;
                if (Build.VERSION.SDK_INT >= 34) {
                    startForeground(ID, b.build(), want);
                } else if (Build.VERSION.SDK_INT >= 30 && want != TYPE_SPECIAL_USE) {
                    startForeground(ID, b.build(), want);
                } else if (Build.VERSION.SDK_INT == 29 && (want & TYPE_MEDIA_PROJECTION) != 0) {
                    startForeground(ID, b.build(), TYPE_MEDIA_PROJECTION);
                } else {
                    startForeground(ID, b.build());
                }
            } else {
                ((NotificationManager) getSystemService(Context.NOTIFICATION_SERVICE)).notify(ID, b.build());
            }
        } catch (Throwable t) {
            Bridge.failed(t);
        }
        if (rec != recording) {
            recording = rec;
            RecordTile.again(ctx);
        }
    }

    // ---------- the phone's sound ----------

    // grant - the person has allowed it. Since Android 14 the order is strict: first the service of this kind, then the right.
    static void grant(Context ctx, int code, Intent data) {
        wanted = true;
        Intent i = new Intent(ctx, RecorderService.class);
        i.putExtra("what", Bridge.starting);
        i.putExtra("code", code);
        i.putExtra("data", data);
        ctx.startForegroundService(i);
    }

    private void granted(int code, Intent data) {
        dropSound();
        android.media.projection.MediaProjectionManager m =
                (android.media.projection.MediaProjectionManager) getSystemService(Context.MEDIA_PROJECTION_SERVICE);
        final android.media.projection.MediaProjection p = m.getMediaProjection(code, data);
        p.registerCallback(new android.media.projection.MediaProjection.Callback() {
            @Override public void onStop() { // the person ended it in the status bar, or Android did when the phone was locked
                if (projection == p) {
                    Bridge.act("sound-over");
                }
            }
        }, new android.os.Handler(android.os.Looper.getMainLooper()));
        projection = p;
    }

    static synchronized boolean startSound() {
        RecorderService s = running;
        if (s == null || s.projection == null) {
            throw new IllegalStateException("no right to the phone's sound");
        }
        s.sound = new PhoneSound(s.projection);
        s.sound.start();
        return true;
    }

    static synchronized void stopSound() {
        RecorderService s = running;
        if (s != null) {
            s.dropSound();
        }
    }

    private void dropSound() {
        android.media.projection.MediaProjection p = projection;
        projection = null; // first: its end is ours, not a trouble
        if (sound != null) {
            sound.finish();
            sound = null;
        }
        if (p != null) {
            p.stop();
        }
    }

    @Override public int onStartCommand(Intent intent, int flags, int startId) {
        Bridge.channel(getApplicationContext());
        String what = intent == null ? null : intent.getStringExtra("what");
        if (what == null) {
            stopSelf();
            return START_NOT_STICKY;
        }
        Intent data = intent.getParcelableExtra("data");
        asked = data != null;
        say(what);
        running = this;
        if (asked) {
            try {
                granted(intent.getIntExtra("code", 0), data);
                Bridge.act("sound-yes");
            } catch (Throwable t) {
                Bridge.failed(t);
                Bridge.act("sound-no");
            }
            asked = false;
        }
        if (awake == null) {
            awake = ((PowerManager) getSystemService(Context.POWER_SERVICE)).newWakeLock(PowerManager.PARTIAL_WAKE_LOCK, "aidevance:recorder");
            awake.setReferenceCounted(false);
            awake.acquire();
        }
        if (!wanted) stopSelf();
        return START_NOT_STICKY;
    }

    @Override public void onDestroy() {
        dropSound();
        running = null;
        if (recording) {
            recording = false;
            RecordTile.again(getApplicationContext());
        }
        if (awake != null) {
            awake.release();
        }
        super.onDestroy();
    }

    @Override public IBinder onBind(Intent intent) {
        return null;
    }
}
