// The default speakers of Windows: waveOut.
#include <windows.h>
#include <mmsystem.h>
#include <stdlib.h>
#include <string.h>

#include "out.h"

// Mono, 16 bit, 48 kHz; a ring of buffers of 60 ms.
enum { bufs = 5, samples = 2880 };
struct out {
	HWAVEOUT h;
	HANDLE ev;
	WAVEHDR hdr[bufs];
	short data[bufs][samples];
	int next;
};

out *out_open(int *code) {
	out *o = (out *)calloc(1, sizeof *o);
	o->ev = CreateEventW(NULL, FALSE, FALSE, NULL);
	WAVEFORMATEX f = {WAVE_FORMAT_PCM, 1, 48000, 96000, 2, 16, 0};
	*code = (int)waveOutOpen(&o->h, WAVE_MAPPER, &f, (DWORD_PTR)o->ev, 0, CALLBACK_EVENT);
	if (*code) {
		CloseHandle(o->ev);
		free(o);
		return NULL;
	}
	for (int i = 0; i < bufs; i++) {
		o->hdr[i].lpData = (LPSTR)o->data[i];
		o->hdr[i].dwBufferLength = samples * 2;
		waveOutPrepareHeader(o->h, &o->hdr[i], sizeof(WAVEHDR));
		o->hdr[i].dwFlags |= WHDR_DONE;
	}
	return o;
}

// out_write: 1 - taken; 0 - no room within a moment; -1 - the device is gone.
int out_write(out *o, const short *pcm, int n) {
	WAVEHDR *w = &o->hdr[o->next];
	if (!(w->dwFlags & WHDR_DONE)) {
		WaitForSingleObject(o->ev, 50);
		if (!(w->dwFlags & WHDR_DONE)) return 0;
	}
	memcpy(o->data[o->next], pcm, (size_t)n * 2);
	w->dwBufferLength = (DWORD)n * 2;
	w->dwFlags &= ~WHDR_DONE;
	if (waveOutWrite(o->h, w, sizeof *w)) {
		w->dwFlags |= WHDR_DONE;
		return -1;
	}
	o->next = (o->next + 1) % bufs;
	return 1;
}

int out_busy(out *o) {
	for (int i = 0; i < bufs; i++)
		if (!(o->hdr[i].dwFlags & WHDR_DONE)) return 1;
	return 0;
}

unsigned out_heard(out *o) {
	MMTIME t;
	t.wType = TIME_SAMPLES;
	if (waveOutGetPosition(o->h, &t, sizeof t)) return 0;
	return t.wType == TIME_SAMPLES ? t.u.sample : t.wType == TIME_BYTES ? t.u.cb / 2 : t.u.ms * 48;
}

void out_close(out *o) {
	waveOutReset(o->h);
	for (int i = 0; i < bufs; i++) waveOutUnprepareHeader(o->h, &o->hdr[i], sizeof(WAVEHDR));
	waveOutClose(o->h);
	CloseHandle(o->ev);
	free(o);
}
