// The sound out: mono, 16 bit, 48 kHz, in pieces of at most out_samples (60 ms). out_windows.c, out_android.c.
enum { out_samples = 2880 };
typedef struct out out;
out *out_open(int *code); // NULL - *code says why
// 1 - taken; 0 - no room within a moment; -1 - the device is gone.
int out_write(out *o, const short *pcm, int n);
int out_busy(out *o); // something is still to be heard
unsigned out_heard(out *o); // samples heard
void out_close(out *o);
