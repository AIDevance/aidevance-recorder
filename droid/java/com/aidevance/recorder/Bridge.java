// AIDevance Recorder on Android: what only the system's own Java interfaces give. Go calls these static methods (package
// droid); every one catches its own failures and leaves the reason, or a result, in lastError. After Pulsar Direct's Bridge.
package com.aidevance.recorder;

import android.app.Activity;
import android.app.NotificationChannel;
import android.app.NotificationManager;
import android.content.ClipData;
import android.content.ContentResolver;
import android.content.Context;
import android.content.Intent;
import android.content.pm.PackageManager;
import android.database.Cursor;
import android.net.Uri;
import android.os.Build;
import android.os.Environment;
import android.provider.MediaStore;
import android.provider.Settings;

import java.io.File;

public final class Bridge {
    private Bridge() {}

    static final String CHANNEL = "recording";
    private static final String MIC = "android.permission.RECORD_AUDIO";
    private static final String NOTES = "android.permission.POST_NOTIFICATIONS";
    private static final String FILES = "android.permission.WRITE_EXTERNAL_STORAGE";

    private static volatile String lastError = "";

    public static String lastError() {
        return lastError;
    }

    static void failed(Throwable t) {
        lastError = t.getClass().getSimpleName() + ": " + t.getMessage();
    }

    // act - a button of the notification was pressed: Go does it (droid_android.go).
    static native void act(String what);

    static int smallIcon(Context ctx) {
        return android.R.drawable.ic_btn_speak_now;
    }

    static void channel(Context ctx) {
        NotificationManager nm = (NotificationManager) ctx.getSystemService(Context.NOTIFICATION_SERVICE);
        NotificationChannel c = new NotificationChannel(CHANNEL, "Recording · Запись", NotificationManager.IMPORTANCE_LOW);
        c.setShowBadge(false);
        c.setLockscreenVisibility(android.app.Notification.VISIBILITY_PUBLIC);
        nm.createNotificationChannel(c);
    }

    // ---------- what the person allows ----------

    private static boolean has(Context ctx, String p) {
        return ctx.checkSelfPermission(p) == PackageManager.PERMISSION_GRANTED;
    }

    public static boolean micAllowed(Context ctx, String unused) {
        return has(ctx, MIC);
    }

    // askStart - the system's questions at the first start: the microphone, and the notification a recording goes on by with
    // the screen off. ctx must be the window's Activity.
    public static boolean askStart(Context ctx, String unused) {
        try {
            if (!(ctx instanceof Activity)) {
                lastError = "no window";
                return false;
            }
            java.util.List<String> ask = new java.util.ArrayList<>();
            if (!has(ctx, MIC)) ask.add(MIC);
            if (Build.VERSION.SDK_INT >= 33 && !has(ctx, NOTES)) ask.add(NOTES);
            if (Build.VERSION.SDK_INT < 30 && !has(ctx, FILES)) ask.add(FILES);
            if (!ask.isEmpty()) ((Activity) ctx).requestPermissions(ask.toArray(new String[0]), 1);
            return true;
        } catch (Throwable t) {
            failed(t);
            return false;
        }
    }

    // openAppSettings - the system's page of this program: a permission refused twice is given only there.
    public static boolean openAppSettings(Context ctx, String unused) {
        try {
            Intent i = new Intent(Settings.ACTION_APPLICATION_DETAILS_SETTINGS, Uri.fromParts("package", ctx.getPackageName(), null));
            i.addFlags(Intent.FLAG_ACTIVITY_NEW_TASK);
            ctx.startActivity(i);
            return true;
        } catch (Throwable t) {
            failed(t);
            return false;
        }
    }

    // ---------- the phone ----------

    // folder - «Documents» of the phone: seen by every file manager, and what is there stays when the program is removed.
    public static boolean folder(Context ctx, String unused) {
        lastError = Environment.getExternalStoragePublicDirectory(Environment.DIRECTORY_DOCUMENTS).getAbsolutePath();
        return true;
    }

    public static boolean timeZone(Context ctx, String unused) {
        lastError = Integer.toString(java.util.TimeZone.getDefault().getOffset(System.currentTimeMillis()) / 60000);
        return true;
    }

    // ---------- the work with the screen off ----------

    // work - what the notification says: "<title>\n<text>\n<seconds of the clock, -1 - none>\n<buttons: name=action, ...>".
    // Empty - the work is over.
    public static boolean work(Context ctx, String what) {
        try {
            Intent i = new Intent(ctx, RecorderService.class);
            if (what.isEmpty()) {
                RecorderService.over(ctx);
                return true;
            }
            i.putExtra("what", what);
            RecorderService.want();
            if (RecorderService.up()) {
                RecorderService.show(what);
            } else {
                ctx.startForegroundService(i);
            }
            return true;
        } catch (Throwable t) {
            failed(t);
            return false;
        }
    }

    // tell - a word to the person while the window is closed: «the text is ready».
    public static boolean tell(Context ctx, String words) {
        try {
            channel(ctx);
            Intent open = ctx.getPackageManager().getLaunchIntentForPackage(ctx.getPackageName());
            android.app.PendingIntent tap = android.app.PendingIntent.getActivity(ctx, 0, open,
                    android.app.PendingIntent.FLAG_UPDATE_CURRENT | android.app.PendingIntent.FLAG_IMMUTABLE);
            android.app.Notification n = new android.app.Notification.Builder(ctx, CHANNEL).setContentTitle("AIDevance Recorder")
                    .setContentText(words).setSmallIcon(smallIcon(ctx)).setContentIntent(tap).setAutoCancel(true).build();
            ((NotificationManager) ctx.getSystemService(Context.NOTIFICATION_SERVICE)).notify(2, n);
            return true;
        } catch (Throwable t) {
            failed(t);
            return false;
        }
    }

    // ---------- other programs ----------

    public static boolean openUrl(Context ctx, String url) {
        try {
            Intent i = new Intent(Intent.ACTION_VIEW, Uri.parse(url));
            i.addFlags(Intent.FLAG_ACTIVITY_NEW_TASK);
            ctx.startActivity(i);
            return true;
        } catch (Throwable t) {
            failed(t);
            return false;
        }
    }

    private static String kind(String path) {
        return path.endsWith(".ogg") ? "audio/ogg" : "text/plain";
    }

    // uriOf a file of ours as the system names it for other programs.
    private static Uri uriOf(Context ctx, String path) throws Exception {
        ContentResolver cr = ctx.getContentResolver();
        for (int i = 0; i < 2; i++) {
            Uri all = MediaStore.Files.getContentUri("external");
            try (Cursor c = cr.query(all, new String[] {MediaStore.MediaColumns._ID}, MediaStore.MediaColumns.DATA + "=?", new String[] {path}, null)) {
                if (c != null && c.moveToFirst()) {
                    long id = c.getLong(0);
                    Uri base = path.endsWith(".ogg") ? MediaStore.Audio.Media.EXTERNAL_CONTENT_URI : all;
                    return android.content.ContentUris.withAppendedId(base, id);
                }
            }
            final java.util.concurrent.CountDownLatch done = new java.util.concurrent.CountDownLatch(1);
            android.media.MediaScannerConnection.scanFile(ctx, new String[] {path}, new String[] {kind(path)},
                    new android.media.MediaScannerConnection.OnScanCompletedListener() {
                        @Override public void onScanCompleted(String p, Uri u) {
                            done.countDown();
                        }
                    });
            done.await(5, java.util.concurrent.TimeUnit.SECONDS);
        }
        throw new java.io.FileNotFoundException(new File(path).getName());
    }

    // share - "<title>\n<path, or empty>\n<words>": the system's «Share» window.
    public static boolean share(Context ctx, String what) {
        try {
            String[] p = what.split("\n", 3);
            Intent i = new Intent(Intent.ACTION_SEND);
            if (!p[1].isEmpty()) {
                Uri u = uriOf(ctx, p[1]);
                i.setType(kind(p[1]));
                i.putExtra(Intent.EXTRA_STREAM, u);
                i.setClipData(ClipData.newRawUri(p[0], u));
                i.addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION);
            } else {
                i.setType("text/plain");
                i.putExtra(Intent.EXTRA_TEXT, p[2]);
                i.putExtra(Intent.EXTRA_SUBJECT, p[0]);
            }
            Intent c = Intent.createChooser(i, p[0]);
            c.addFlags(Intent.FLAG_ACTIVITY_NEW_TASK | Intent.FLAG_GRANT_READ_URI_PERMISSION);
            ctx.startActivity(c);
            return true;
        } catch (Throwable t) {
            failed(t);
            return false;
        }
    }

    // view - a file in what the phone opens it with.
    public static boolean view(Context ctx, String path) {
        try {
            Intent i = new Intent(Intent.ACTION_VIEW);
            i.setDataAndType(uriOf(ctx, path), kind(path));
            i.addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION | Intent.FLAG_ACTIVITY_NEW_TASK);
            ctx.startActivity(i);
            return true;
        } catch (Throwable t) {
            failed(t);
            return false;
        }
    }

    public static boolean copy(Context ctx, String words) {
        try {
            android.content.ClipboardManager cm = (android.content.ClipboardManager) ctx.getSystemService(Context.CLIPBOARD_SERVICE);
            cm.setPrimaryClip(ClipData.newPlainText("AIDevance Recorder", words));
            return true;
        } catch (Throwable t) {
            failed(t);
            return false;
        }
    }
}
