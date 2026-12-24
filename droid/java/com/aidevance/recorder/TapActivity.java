// The button in the phone's shade begins a recording without the program's window. Android gives the microphone only to a program
// that is seen, so this window without a face is there for the moment of the beginning.
package com.aidevance.recorder;

import android.app.Activity;
import android.content.Intent;
import android.os.Bundle;
import android.os.Handler;
import android.os.Looper;

public final class TapActivity extends Activity {
    private final Handler later = new Handler(Looper.getMainLooper());
    private int waited;

    @Override public void onCreate(Bundle state) {
        super.onCreate(state);
        if (!Bridge.micAllowed(this, "")) { // the first time: the program's window asks for it
            Intent open = getPackageManager().getLaunchIntentForPackage(getPackageName());
            if (open != null) {
                startActivity(open);
            }
            finish();
            return;
        }
        if (state == null) {
            try {
                org.gioui.Gio.init(getApplicationContext()); // the program may not be running yet
                Bridge.act("record");
            } catch (Throwable t) {
                Bridge.failed(t);
                finish();
                return;
            }
        }
        look();
    }

    private void look() {
        if (isFinishing()) {
            return;
        }
        // eight seconds, or as long as Android's own question about the phone's sound is open
        if (RecorderService.recording() || !SoundActivity.open && ++waited > 80) {
            finish();
            return;
        }
        later.postDelayed(new Runnable() {
            @Override public void run() {
                look();
            }
        }, 100);
    }

    @Override public boolean onTouchEvent(android.view.MotionEvent e) {
        finish();
        return true;
    }
}
