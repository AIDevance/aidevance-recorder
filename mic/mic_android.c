// The microphone on Android: AAudio, as a recorder takes it (Pulsar Direct's voice messages, media/audio).
#include "mic_android.h"

#include <aaudio/AAudio.h>
#include <stdlib.h>
#include <time.h>

struct mic {
	AAudioStream *s;
	int64_t read; // frames given out
	int64_t skew; // the moment of frame 0, ns; from the device's own times
	int known;
};

enum { rate = 48000 };

int64_t mic_now(void) {
	struct timespec t;
	clock_gettime(CLOCK_MONOTONIC, &t);
	return (int64_t)t.tv_sec * 1000000000 + t.tv_nsec;
}

mic *mic_open(int *code) {
	AAudioStreamBuilder *b = NULL;
	mic *m = calloc(1, sizeof *m);
	aaudio_result_t r = AAudio_createStreamBuilder(&b);
	if (r == AAUDIO_OK) {
		AAudioStreamBuilder_setDirection(b, AAUDIO_DIRECTION_INPUT);
		AAudioStreamBuilder_setSampleRate(b, rate);
		AAudioStreamBuilder_setChannelCount(b, 1);
		AAudioStreamBuilder_setFormat(b, AAUDIO_FORMAT_PCM_FLOAT);
		AAudioStreamBuilder_setSharingMode(b, AAUDIO_SHARING_MODE_SHARED);
		AAudioStreamBuilder_setPerformanceMode(b, AAUDIO_PERFORMANCE_MODE_NONE);
		AAudioStreamBuilder_setBufferCapacityInFrames(b, rate); // a second: a busy phone loses nothing
		if (__builtin_available(android 28, *)) AAudioStreamBuilder_setInputPreset(b, AAUDIO_INPUT_PRESET_GENERIC);
		r = AAudioStreamBuilder_openStream(b, &m->s);
		AAudioStreamBuilder_delete(b);
	}
	if (r == AAUDIO_OK && (r = AAudioStream_requestStart(m->s)) != AAUDIO_OK) AAudioStream_close(m->s);
	*code = r;
	if (r == AAUDIO_OK) return m;
	free(m);
	return NULL;
}

int mic_read(mic *m, float *out, int max, int64_t *ns) {
	aaudio_result_t n = AAudioStream_read(m->s, out, max, 100000000);
	if (n < 0) return -1;
	if (n == 0) return 0;
	int64_t at = 0, t = 0;
	if (AAudioStream_getTimestamp(m->s, CLOCK_MONOTONIC, &at, &t) == AAUDIO_OK && t > 0) {
		m->skew = t - at * 1000000000 / rate;
		m->known = 1;
	} else if (!m->known) { // no times from the device yet: what has just come began this long ago
		m->skew = mic_now() - (m->read + n) * 1000000000 / rate;
	}
	*ns = m->skew + m->read * 1000000000 / rate;
	m->read += n;
	return n;
}

int mic_device(mic *m) { return AAudioStream_getDeviceId(m->s); }

void mic_close(mic *m) {
	AAudioStream_requestStop(m->s);
	AAudioStream_close(m->s);
	free(m);
}
