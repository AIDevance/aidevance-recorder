#include <stdint.h>
typedef struct mic mic;
// The microphone: mono, 48 kHz, float. NULL - *code says why (an aaudio_result_t).
mic *mic_open(int *code);
// n samples at most into out, waiting up to 100 ms; *ns - the moment of the first one by CLOCK_MONOTONIC. 0 - none now, -1 - the
// device is gone: open again.
int mic_read(mic *m, float *out, int max, int64_t *ns);
int mic_device(mic *m);
void mic_close(mic *m);
int64_t mic_now(void);
