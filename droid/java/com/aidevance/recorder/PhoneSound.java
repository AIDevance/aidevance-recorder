// What the phone itself plays - a video, music, another program - as Android gives it (AudioPlaybackCapture, Android 10 and
// newer): mono, 16 bit, 48 kHz, to Go. Calls are not given to any program, and a program may keep its sound to itself.
package com.aidevance.recorder;

import android.media.AudioAttributes;
import android.media.AudioFormat;
import android.media.AudioPlaybackCaptureConfiguration;
import android.media.AudioRecord;
import android.media.AudioTimestamp;
import android.media.projection.MediaProjection;

final class PhoneSound extends Thread {
    private static final int RATE = 48000;

    private final AudioRecord rec;
    private volatile boolean stop;

    // got - n samples; ns - the moment of the first one by CLOCK_MONOTONIC.
    static native void got(short[] pcm, int n, long ns);

    PhoneSound(MediaProjection p) {
        super("phone-sound");
        AudioPlaybackCaptureConfiguration c = new AudioPlaybackCaptureConfiguration.Builder(p)
                .addMatchingUsage(AudioAttributes.USAGE_MEDIA)
                .addMatchingUsage(AudioAttributes.USAGE_GAME)
                .addMatchingUsage(AudioAttributes.USAGE_UNKNOWN)
                .build();
        rec = new AudioRecord.Builder()
                .setAudioPlaybackCaptureConfig(c)
                .setAudioFormat(new AudioFormat.Builder().setEncoding(AudioFormat.ENCODING_PCM_16BIT)
                        .setSampleRate(RATE).setChannelMask(AudioFormat.CHANNEL_IN_MONO).build())
                .setBufferSizeInBytes(RATE * 2) // a second: a busy phone loses nothing
                .build();
        rec.startRecording();
        if (rec.getRecordingState() != AudioRecord.RECORDSTATE_RECORDING) {
            rec.release();
            throw new IllegalStateException("the phone's sound did not start");
        }
    }

    @Override public void run() {
        android.os.Process.setThreadPriority(android.os.Process.THREAD_PRIORITY_AUDIO);
        short[] pcm = new short[RATE / 50];
        AudioTimestamp ts = new AudioTimestamp();
        long read = 0, skew = 0;
        boolean known = false;
        while (!stop) {
            int n = rec.read(pcm, 0, pcm.length);
            if (n < 0) {
                break;
            }
            if (rec.getTimestamp(ts, AudioTimestamp.TIMEBASE_MONOTONIC) == AudioRecord.SUCCESS && ts.nanoTime > 0) {
                skew = ts.nanoTime - ts.framePosition * 1000000000L / RATE;
                known = true;
            } else if (!known) { // no times from the system yet: what has just come began this long ago
                skew = System.nanoTime() - (read + n) * 1000000000L / RATE;
            }
            got(pcm, n, skew + read * 1000000000L / RATE);
            read += n;
        }
        try {
            rec.stop();
        } catch (Throwable t) {
            Bridge.failed(t);
        }
        rec.release();
        if (!stop) {
            Bridge.act("sound-over");
        }
    }

    void finish() {
        stop = true;
        try {
            join(1000);
        } catch (InterruptedException e) {
            Thread.currentThread().interrupt();
        }
    }
}
