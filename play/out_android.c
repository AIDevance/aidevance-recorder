// The phone's speaker or headphones: AAudio, as media.
#include <aaudio/AAudio.h>
#include <stdlib.h>

#include "out.h"

struct out {
	AAudioStream *s;
	int64_t written;
};

out *out_open(int *code) {
	AAudioStreamBuilder *b = NULL;
	out *o = calloc(1, sizeof *o);
	aaudio_result_t r = AAudio_createStreamBuilder(&b);
	if (r == AAUDIO_OK) {
		AAudioStreamBuilder_setDirection(b, AAUDIO_DIRECTION_OUTPUT);
		AAudioStreamBuilder_setSampleRate(b, 48000);
		AAudioStreamBuilder_setChannelCount(b, 1);
		AAudioStreamBuilder_setFormat(b, AAUDIO_FORMAT_PCM_I16);
		AAudioStreamBuilder_setPerformanceMode(b, AAUDIO_PERFORMANCE_MODE_NONE);
		AAudioStreamBuilder_setBufferCapacityInFrames(b, 5 * out_samples);
		if (__builtin_available(android 28, *)) {
			AAudioStreamBuilder_setUsage(b, AAUDIO_USAGE_MEDIA);
			AAudioStreamBuilder_setContentType(b, AAUDIO_CONTENT_TYPE_SPEECH);
		}
		r = AAudioStreamBuilder_openStream(b, &o->s);
		AAudioStreamBuilder_delete(b);
	}
	if (r == AAUDIO_OK && (r = AAudioStream_requestStart(o->s)) != AAUDIO_OK) AAudioStream_close(o->s);
	*code = r;
	if (r == AAUDIO_OK) return o;
	free(o);
	return NULL;
}

int out_write(out *o, const short *pcm, int n) {
	for (int done = 0; done < n;) { // a piece is taken whole
		aaudio_result_t r = AAudioStream_write(o->s, pcm + done, n - done, 200000000);
		if (r < 0) return -1;
		if (r == 0 && done == 0) return 0;
		done += r;
		o->written += r;
	}
	return 1;
}

unsigned out_heard(out *o) {
	int64_t n = AAudioStream_getFramesRead(o->s);
	return n > 0 ? (unsigned)n : 0;
}

int out_busy(out *o) {
	aaudio_stream_state_t s = AAudioStream_getState(o->s);
	return s != AAUDIO_STREAM_STATE_DISCONNECTED && AAudioStream_getFramesRead(o->s) < o->written;
}

void out_close(out *o) {
	AAudioStream_requestStop(o->s);
	AAudioStream_close(o->s);
	free(o);
}
