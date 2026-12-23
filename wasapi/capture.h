#include <wchar.h>
typedef struct cap cap;
// loopback 0 - the default microphone, 1 - what the default speakers play. NULL - *hr says why.
cap *cap_open(int loopback, long *hr);
// the next block: n samples into out, *t - the moment of the first one (100 ns of QueryPerformanceCounter); 0 - none now,
// -1 - the device is gone or another one is the default now: open again.
int cap_next(cap *c, float *out, int max, long long *t);
void cap_name(cap *c, wchar_t *out, int n);
int cap_muted(cap *c);
int cap_moved(cap *c);
void cap_close(cap *c);
long long cap_now(void);
