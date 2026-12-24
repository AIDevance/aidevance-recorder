// What the system answers to a new version handed to it (Bridge.install), and that it is in place.
package com.aidevance.recorder;

import android.content.BroadcastReceiver;
import android.content.Context;
import android.content.Intent;
import android.content.pm.PackageInstaller;

public final class InstallReceiver extends BroadcastReceiver {
    @Override public void onReceive(Context ctx, Intent intent) {
        if (intent == null) {
            return;
        }
        boolean ru = Bridge.russian(ctx);
        if (Intent.ACTION_MY_PACKAGE_REPLACED.equals(intent.getAction())) { // the old one was closed by the system
            Bridge.tell(ctx, ru ? "Программа обновлена. Нажмите, чтобы открыть." : "The program is updated. Press to open it.");
            return;
        }
        int st = intent.getIntExtra(PackageInstaller.EXTRA_STATUS, PackageInstaller.STATUS_FAILURE);
        if (st == PackageInstaller.STATUS_SUCCESS) {
            return;
        }
        String no = "install-no:" + intent.getStringExtra(PackageInstaller.EXTRA_STATUS_MESSAGE);
        if (st == PackageInstaller.STATUS_FAILURE_ABORTED) { // the person said no
            no = "install-held";
        }
        if (st == PackageInstaller.STATUS_PENDING_USER_ACTION) {
            Intent ask = (Intent) intent.getParcelableExtra(Intent.EXTRA_INTENT);
            if (intent.getBooleanExtra("front", false) && ask != null) {
                try {
                    ask.addFlags(Intent.FLAG_ACTIVITY_NEW_TASK);
                    ctx.startActivity(ask);
                    return;
                } catch (Throwable t) {
                    no = "install-no:" + t.getMessage();
                }
            } else { // nobody is there to be asked: the button in the window does it
                try {
                    ctx.getPackageManager().getPackageInstaller().abandonSession(intent.getIntExtra(PackageInstaller.EXTRA_SESSION_ID, 0));
                } catch (Throwable t) {
                    Bridge.failed(t);
                }
                String v = intent.getStringExtra("version");
                Bridge.tell(ctx, ru ? "Готова версия " + v + ". Откройте программу и нажмите «Поставить»."
                        : "Version " + v + " is ready. Open the program and press “Install”.");
                no = "install-held";
            }
        }
        try {
            Bridge.act(no);
        } catch (Throwable t) { // the program is not running
            Bridge.failed(t);
        }
    }
}
