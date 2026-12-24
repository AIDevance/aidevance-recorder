#include <stdint.h>
typedef struct sp_dlls sp_dlls;
typedef struct sp_rec sp_rec;
typedef struct sp_punct sp_punct;
// The engine: on Windows sherpa-onnx-c-api.dll and onnxruntime.dll of a folder, on Android the libraries of the APK. Paths are
// UTF-8. NULL - err says why. Loaded once for the process.
sp_dlls *sp_load(const char *dir, char *err, int n);
// A recognizer of a language's folder: ru - streaming zipformer, else moonshine. One may recognize on several threads.
sp_rec *sp_open(sp_dlls *d, const char *dir, int ru);
// The words of 16 kHz mono sound, malloc'ed; NULL - failed.
char *sp_recognize(sp_rec *r, const float *pcm, int n);
void sp_close(sp_rec *r);
// The punctuation model: labels of n tokens (the index of the best of classes for each) into out; 0 - done.
sp_punct *sp_punct_open(sp_dlls *d, const char *model, char *err, int n);
int sp_punct_run(sp_punct *p, const int64_t *ids, int n, int classes, int32_t *out, char *err, int errn);
void sp_punct_close(sp_punct *p);
// This thread gives way to every other program and to a recording (1), or not (0).
void sp_background(int on);
