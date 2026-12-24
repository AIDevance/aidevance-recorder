// Android's own question before the sound of other programs is recorded. A window without a face: it asks and hands the answer
// to the service. The answer serves for one recording - so it is with Android itself since version 14.
package com.aidevance.recorder;

import android.app.Activity;
import android.content.Context;
import android.content.Intent;
import android.media.projection.MediaProjectionConfig;
import android.media.projection.MediaProjectionManager;
import android.os.Build;
import android.os.Bundle;

public final class SoundActivity extends Activity {
    static volatile boolean open; // the question is on the screen
    private boolean answered;

    @Override public void onCreate(Bundle state) {
        super.onCreate(state);
        open = true;
        if (state != null) {
            return; // made anew while the question is open: its answer still comes
        }
        try {
            MediaProjectionManager m = (MediaProjectionManager) getSystemService(Context.MEDIA_PROJECTION_SERVICE);
            // the whole phone, not «one program»: which one speaks is not known beforehand
            startActivityForResult(Build.VERSION.SDK_INT >= 34
                    ? m.createScreenCaptureIntent(MediaProjectionConfig.createConfigForDefaultDisplay())
                    : m.createScreenCaptureIntent(), 1);
        } catch (Throwable t) {
            Bridge.failed(t);
            finish();
        }
    }

    @Override protected void onActivityResult(int code, int result, Intent data) {
        if (result == RESULT_OK && data != null) {
            answered = true;
            try {
                RecorderService.grant(this, result, data);
            } catch (Throwable t) {
                Bridge.failed(t);
                answered = false;
            }
        }
        finish();
    }

    @Override protected void onDestroy() {
        if (isFinishing()) {
            open = false;
            if (!answered) {
                Bridge.act("sound-no");
            }
        }
        super.onDestroy();
    }
}
