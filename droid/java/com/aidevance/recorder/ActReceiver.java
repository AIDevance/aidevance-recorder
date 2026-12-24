// A button of the notification: «Pause», «Stop».
package com.aidevance.recorder;

import android.content.BroadcastReceiver;
import android.content.Context;
import android.content.Intent;

public final class ActReceiver extends BroadcastReceiver {
    @Override public void onReceive(Context ctx, Intent intent) {
        String what = intent == null ? null : intent.getStringExtra("do");
        if (what == null || !RecorderService.up()) { // the program that made the notification is gone
            return;
        }
        try {
            Bridge.act(what);
        } catch (Throwable t) {
            Bridge.failed(t);
        }
    }
}
