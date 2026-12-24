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

    static final String CHANNEL = "work"; // an existing channel's importance is the person's: a new one has a new name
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
        nm.deleteNotificationChannel("recording"); // of the first trial builds
        // not LOW: those lie folded at the shade's bottom and may be kept off the locked screen; no sound all the same
        NotificationChannel c = new NotificationChannel(CHANNEL, "Recording · Запись", NotificationManager.IMPORTANCE_DEFAULT);
        c.setSound(null, null);
        c.enableVibration(false);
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

    // bars of the system above and below the window: of the window's colour ("#rrggbb"), their signs dark.
    public static boolean bars(Context ctx, String color) {
        if (!(ctx instanceof Activity)) {
            lastError = "no window";
            return false;
        }
        final android.view.Window w = ((Activity) ctx).getWindow();
        final int c = android.graphics.Color.parseColor(color);
        ((Activity) ctx).runOnUiThread(new Runnable() {
            @Override public void run() {
                try {
                    w.setStatusBarColor(c);
                    w.setNavigationBarColor(c);
                    if (Build.VERSION.SDK_INT >= 29) w.setNavigationBarContrastEnforced(false);
                    if (Build.VERSION.SDK_INT >= 30) {
                        int dark = android.view.WindowInsetsController.APPEARANCE_LIGHT_STATUS_BARS
                                | android.view.WindowInsetsController.APPEARANCE_LIGHT_NAVIGATION_BARS;
                        w.getDecorView().getWindowInsetsController().setSystemBarsAppearance(dark, dark);
                    } else {
                        android.view.View v = w.getDecorView();
                        v.setSystemUiVisibility(v.getSystemUiVisibility() | android.view.View.SYSTEM_UI_FLAG_LIGHT_STATUS_BAR
                                | android.view.View.SYSTEM_UI_FLAG_LIGHT_NAVIGATION_BAR);
                    }
                } catch (Throwable t) {
                    failed(t);
                }
            }
        });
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

    // untell - the window is open: what was told is seen there.
    public static boolean untell(Context ctx, String unused) {
        ((NotificationManager) ctx.getSystemService(Context.NOTIFICATION_SERVICE)).cancel(2);
        return true;
    }

    // ---------- the phone's sound ----------

    static volatile String starting = ""; // what the notification says while the recording is about to begin

    // askSound - Android's question about the sound of other programs; the answer comes to act: sound-yes, sound-no.
    public static boolean askSound(Context ctx, String what) {
        if (Build.VERSION.SDK_INT < 29) {
            lastError = "needs Android 10";
            return false;
        }
        try {
            starting = what;
            Intent i = new Intent(ctx, SoundActivity.class);
            i.addFlags(Intent.FLAG_ACTIVITY_NEW_TASK);
            ctx.startActivity(i);
            return true;
        } catch (Throwable t) {
            failed(t);
            return false;
        }
    }

    public static boolean startSound(Context ctx, String unused) {
        try {
            return RecorderService.startSound();
        } catch (Throwable t) {
            failed(t);
            return false;
        }
    }

    public static boolean stopSound(Context ctx, String unused) {
        try {
            RecorderService.stopSound();
            return true;
        } catch (Throwable t) {
            failed(t);
            return false;
        }
    }

    // words - the language of the window, for the button in the shade.
    public static boolean words(Context ctx, String lang) {
        ctx.getSharedPreferences("recorder", Context.MODE_PRIVATE).edit().putBoolean("ru", "ru".equals(lang)).apply();
        RecordTile.again(ctx);
        return true;
    }

    // ---------- a new version (as Pulsar Direct installs its own) ----------

    // mobile - the network in use is the phone's own, paid by the megabyte; Wi-Fi is not, whatever Android marks it as.
    public static boolean mobile(Context ctx, String unused) {
        try {
            android.net.ConnectivityManager cm = (android.net.ConnectivityManager) ctx.getSystemService(Context.CONNECTIVITY_SERVICE);
            android.net.Network n = cm == null ? null : cm.getActiveNetwork();
            android.net.NetworkCapabilities c = n == null ? null : cm.getNetworkCapabilities(n);
            return c != null && c.hasTransport(android.net.NetworkCapabilities.TRANSPORT_CELLULAR)
                    && !c.hasTransport(android.net.NetworkCapabilities.TRANSPORT_WIFI)
                    && !c.hasTransport(android.net.NetworkCapabilities.TRANSPORT_ETHERNET);
        } catch (Throwable t) {
            return false;
        }
    }

    // install - "<1 - the window is in front, 0 - not>\n<version>\n<file>": the checked APK is handed to the system as an update of
    // this program. Android 12 and newer asks nothing when the version there was installed by this program itself; else it asks
    // the person (InstallReceiver). The answer comes to act: install-held, install-no.
    public static boolean install(Context ctx, String what) {
        try {
            String[] p = what.split("\n", 3);
            File f = new File(p[2]);
            android.content.pm.PackageInstaller pi = ctx.getPackageManager().getPackageInstaller();
            android.content.pm.PackageInstaller.SessionParams sp = new android.content.pm.PackageInstaller.SessionParams(
                    android.content.pm.PackageInstaller.SessionParams.MODE_FULL_INSTALL);
            sp.setAppPackageName(ctx.getPackageName());
            sp.setSize(f.length());
            if (Build.VERSION.SDK_INT >= 31) {
                sp.setRequireUserAction(android.content.pm.PackageInstaller.SessionParams.USER_ACTION_NOT_REQUIRED);
            }
            int id = pi.createSession(sp);
            android.content.pm.PackageInstaller.Session s = pi.openSession(id);
            try {
                try (java.io.InputStream in = new java.io.FileInputStream(f);
                     java.io.OutputStream o = s.openWrite("recorder.apk", 0, f.length())) {
                    byte[] b = new byte[1 << 16];
                    for (int n; (n = in.read(b)) > 0; ) {
                        o.write(b, 0, n);
                    }
                    s.fsync(o);
                }
                Intent back = new Intent(ctx, InstallReceiver.class);
                back.putExtra("front", p[0].equals("1"));
                back.putExtra("version", p[1]);
                int flags = android.app.PendingIntent.FLAG_UPDATE_CURRENT;
                if (Build.VERSION.SDK_INT >= 31) {
                    flags |= android.app.PendingIntent.FLAG_MUTABLE; // the system adds its answer to it
                }
                s.commit(android.app.PendingIntent.getBroadcast(ctx, id, back, flags).getIntentSender());
            } catch (Throwable t) {
                s.abandon();
                throw t;
            } finally {
                s.close();
            }
            return true;
        } catch (Throwable t) {
            failed(t);
            return false;
        }
    }

    static boolean russian(Context ctx) {
        return ctx.getSharedPreferences("recorder", Context.MODE_PRIVATE).getBoolean("ru", false);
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

    // openFolder of the phone's memory in its file manager: Samsung's «My files», else the system's «Files».
    public static boolean openFolder(Context ctx, String path) {
        try {
            Intent my = new Intent("samsung.myfiles.intent.action.LAUNCH_MY_FILES");
            my.putExtra("samsung.myfiles.intent.extra.START_PATH", path);
            my.addFlags(Intent.FLAG_ACTIVITY_NEW_TASK);
            try {
                ctx.startActivity(my);
                return true;
            } catch (Exception e) {
                failed(e); // not a Samsung
            }
            String root = Environment.getExternalStorageDirectory().getAbsolutePath() + "/";
            Intent i = new Intent(Intent.ACTION_VIEW);
            i.setDataAndType(android.provider.DocumentsContract.buildDocumentUri("com.android.externalstorage.documents",
                    "primary:" + (path.startsWith(root) ? path.substring(root.length()) : path)),
                    android.provider.DocumentsContract.Document.MIME_TYPE_DIR);
            i.addFlags(Intent.FLAG_ACTIVITY_NEW_TASK | Intent.FLAG_GRANT_READ_URI_PERMISSION);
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
