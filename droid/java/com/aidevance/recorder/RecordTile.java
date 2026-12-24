// The program's button in the phone's shade: a press begins a recording, the next one stops it; lit while one is on.
package com.aidevance.recorder;

import android.app.PendingIntent;
import android.content.ComponentName;
import android.content.Context;
import android.content.Intent;
import android.os.Build;
import android.service.quicksettings.Tile;
import android.service.quicksettings.TileService;

public final class RecordTile extends TileService {
    // again - what the button shows may be old: the system asks for it (onStartListening) when the shade is seen.
    static void again(Context ctx) {
        try {
            requestListeningState(ctx, new ComponentName(ctx, RecordTile.class));
        } catch (Throwable t) {
            Bridge.failed(t); // the person has not put the button into the shade
        }
    }

    @Override public void onStartListening() {
        Tile t = getQsTile();
        if (t == null) {
            return;
        }
        boolean on = RecorderService.recording();
        boolean ru = getSharedPreferences("recorder", MODE_PRIVATE).getBoolean("ru", false);
        t.setState(on ? Tile.STATE_ACTIVE : Tile.STATE_INACTIVE);
        t.setLabel(on ? (ru ? "Идёт запись" : "Recording") : (ru ? "Начать запись" : "Start recording"));
        t.updateTile();
    }

    @Override public void onClick() {
        if (RecorderService.recording()) {
            try {
                Bridge.act("stop");
            } catch (Throwable t) {
                Bridge.failed(t);
            }
            return;
        }
        final Intent i = new Intent(this, TapActivity.class);
        i.addFlags(Intent.FLAG_ACTIVITY_NEW_TASK);
        if (Build.VERSION.SDK_INT >= 34) {
            startActivityAndCollapse(PendingIntent.getActivity(this, 90, i, PendingIntent.FLAG_UPDATE_CURRENT | PendingIntent.FLAG_IMMUTABLE));
        } else {
            startActivityAndCollapse(i);
        }
    }
}
