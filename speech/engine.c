// sherpa-onnx and ONNX Runtime, loaded while the program runs: on Windows from the folder the AIDevance programs share, both by
// their full path, so that the onnxruntime.dll of Windows itself is never taken instead; on Android from the APK.
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#ifdef _WIN32
#include <windows.h>
#else
#include <dlfcn.h>
#include <sys/resource.h>
#define _strdup strdup
#endif
#include "../third_party/sherpa-onnx/c-api.h"
#include "engine.h"

#define F(name) __typeof__(name) *name
struct sp_dlls {
	F(SherpaOnnxCreateOnlineRecognizer);
	F(SherpaOnnxDestroyOnlineRecognizer);
	F(SherpaOnnxCreateOnlineStream);
	F(SherpaOnnxDestroyOnlineStream);
	F(SherpaOnnxOnlineStreamAcceptWaveform);
	F(SherpaOnnxOnlineStreamInputFinished);
	F(SherpaOnnxIsOnlineStreamReady);
	F(SherpaOnnxDecodeOnlineStream);
	F(SherpaOnnxGetOnlineStreamResult);
	F(SherpaOnnxDestroyOnlineRecognizerResult);
	F(SherpaOnnxCreateOfflineRecognizer);
	F(SherpaOnnxDestroyOfflineRecognizer);
	F(SherpaOnnxCreateOfflineStream);
	F(SherpaOnnxDestroyOfflineStream);
	F(SherpaOnnxAcceptWaveformOffline);
	F(SherpaOnnxDecodeOfflineStream);
	F(SherpaOnnxGetOfflineStreamResult);
	F(SherpaOnnxDestroyOfflineRecognizerResult);
	void **ort; // the functions of OrtApi, by their numbers (they only grow at the end, by its promise)
};
#undef F

#ifdef _WIN32
typedef HMODULE lib;
typedef wchar_t pathchar;
#define SYM(h, name) ((void *)GetProcAddress(h, name))
#define DROP(h) FreeLibrary(h)

static void wide(const char *s, wchar_t *out, int n) {
	if (!MultiByteToWideChar(CP_UTF8, 0, s, -1, out, n)) out[0] = 0;
}

static int libs(const char *dir, lib *ort, lib *h, char *err, int n) {
	wchar_t w[900], p[1024];
	wide(dir, w, 900);
	_snwprintf(p, 1023, L"%ls\\onnxruntime.dll", w);
	p[1023] = 0;
	*ort = LoadLibraryExW(p, NULL, LOAD_WITH_ALTERED_SEARCH_PATH);
	_snwprintf(p, 1023, L"%ls\\sherpa-onnx-c-api.dll", w);
	p[1023] = 0;
	*h = *ort ? LoadLibraryExW(p, NULL, LOAD_WITH_ALTERED_SEARCH_PATH) : NULL;
	if (*h) return 1;
	snprintf(err, (size_t)n, "%s: Windows error %lu", *ort ? "sherpa-onnx-c-api.dll" : "onnxruntime.dll", GetLastError());
	if (*ort) FreeLibrary(*ort);
	return 0;
}
#else
typedef void *lib;
typedef char pathchar;
#define SYM(h, name) dlsym(h, name)
#define DROP(h) dlclose(h)

static int libs(const char *dir, lib *ort, lib *h, char *err, int n) { // both lie in the APK: the system finds them by name
	(void)dir;
	*ort = dlopen("libonnxruntime.so", RTLD_NOW | RTLD_LOCAL);
	*h = *ort ? dlopen("libsherpa-onnx-c-api.so", RTLD_NOW | RTLD_LOCAL) : NULL;
	if (*h) return 1;
	const char *why = dlerror();
	snprintf(err, (size_t)n, "%s", why ? why : "dlopen");
	if (*ort) dlclose(*ort);
	return 0;
}
#endif

sp_dlls *sp_load(const char *dir, char *err, int n) {
	lib ort = NULL, h = NULL;
	if (!libs(dir, &ort, &h, err, n)) return NULL;
	sp_dlls *d = (sp_dlls *)calloc(1, sizeof *d);
	const char *no = NULL;
#define G(name)                                                                 \
	d->name = (__typeof__(d->name))SYM(h, #name);              \
	if (!d->name) no = #name;
	G(SherpaOnnxCreateOnlineRecognizer)
	G(SherpaOnnxDestroyOnlineRecognizer)
	G(SherpaOnnxCreateOnlineStream)
	G(SherpaOnnxDestroyOnlineStream)
	G(SherpaOnnxOnlineStreamAcceptWaveform)
	G(SherpaOnnxOnlineStreamInputFinished)
	G(SherpaOnnxIsOnlineStreamReady)
	G(SherpaOnnxDecodeOnlineStream)
	G(SherpaOnnxGetOnlineStreamResult)
	G(SherpaOnnxDestroyOnlineRecognizerResult)
	G(SherpaOnnxCreateOfflineRecognizer)
	G(SherpaOnnxDestroyOfflineRecognizer)
	G(SherpaOnnxCreateOfflineStream)
	G(SherpaOnnxDestroyOfflineStream)
	G(SherpaOnnxAcceptWaveformOffline)
	G(SherpaOnnxDecodeOfflineStream)
	G(SherpaOnnxGetOfflineStreamResult)
	G(SherpaOnnxDestroyOfflineRecognizerResult)
#undef G
	struct base {
		const void *(*api)(uint32_t);
		const char *(*version)(void);
	};
	const struct base *(*get)(void) = (const struct base *(*)(void))SYM(ort, "OrtGetApiBase");
	if (!get) no = "OrtGetApiBase";
	else if (!(d->ort = (void **)get()->api(17))) no = "OrtApi 17";
	if (no) {
		snprintf(err, (size_t)n, "no %s in the engine", no);
		free(d);
		DROP(h);
		DROP(ort);
		return NULL;
	}
	return d;
}

// ---------- recognition ----------

struct sp_rec {
	sp_dlls *d;
	const SherpaOnnxOnlineRecognizer *on;
	const SherpaOnnxOfflineRecognizer *off;
};

sp_rec *sp_open(sp_dlls *d, const char *dir, int ru) {
	char p[4][1200];
	sp_rec *r = (sp_rec *)calloc(1, sizeof *r);
	r->d = d;
	snprintf(p[0], sizeof p[0], "%s/tokens.txt", dir);
	if (ru) {
		snprintf(p[1], sizeof p[1], "%s/encoder.int8.onnx", dir);
		snprintf(p[2], sizeof p[2], "%s/decoder.onnx", dir);
		snprintf(p[3], sizeof p[3], "%s/joiner.int8.onnx", dir);
		SherpaOnnxOnlineRecognizerConfig g;
		memset(&g, 0, sizeof g);
		g.feat_config.sample_rate = 16000;
		g.feat_config.feature_dim = 80;
		g.model_config.transducer.encoder = p[1];
		g.model_config.transducer.decoder = p[2];
		g.model_config.transducer.joiner = p[3];
		g.model_config.tokens = p[0];
		g.model_config.num_threads = 1;
		g.model_config.provider = "cpu";
		g.decoding_method = "greedy_search";
		r->on = d->SherpaOnnxCreateOnlineRecognizer(&g);
	} else {
		snprintf(p[1], sizeof p[1], "%s/encoder_model.ort", dir);
		snprintf(p[2], sizeof p[2], "%s/decoder_model_merged.ort", dir);
		SherpaOnnxOfflineRecognizerConfig g;
		memset(&g, 0, sizeof g);
		g.feat_config.sample_rate = 16000;
		g.feat_config.feature_dim = 80;
		g.model_config.moonshine.encoder = p[1];
		g.model_config.moonshine.merged_decoder = p[2];
		g.model_config.tokens = p[0];
		g.model_config.num_threads = 1;
		g.model_config.provider = "cpu";
		g.decoding_method = "greedy_search";
		r->off = d->SherpaOnnxCreateOfflineRecognizer(&g);
	}
	if (!r->on && !r->off) {
		free(r);
		return NULL;
	}
	return r;
}

char *sp_recognize(sp_rec *r, const float *pcm, int n) {
	sp_dlls *d = r->d;
	char *out = NULL;
	if (r->on) {
		static const float tail[11200]; // 0.7 s: the last word is given out when the model has looked past it
		const SherpaOnnxOnlineStream *s = d->SherpaOnnxCreateOnlineStream(r->on);
		if (!s) return NULL;
		d->SherpaOnnxOnlineStreamAcceptWaveform(s, 16000, pcm, n);
		d->SherpaOnnxOnlineStreamAcceptWaveform(s, 16000, tail, 11200);
		d->SherpaOnnxOnlineStreamInputFinished(s);
		while (d->SherpaOnnxIsOnlineStreamReady(r->on, s)) d->SherpaOnnxDecodeOnlineStream(r->on, s);
		const SherpaOnnxOnlineRecognizerResult *q = d->SherpaOnnxGetOnlineStreamResult(r->on, s);
		if (q) {
			out = _strdup(q->text ? q->text : "");
			d->SherpaOnnxDestroyOnlineRecognizerResult(q);
		}
		d->SherpaOnnxDestroyOnlineStream(s);
	} else {
		const SherpaOnnxOfflineStream *s = d->SherpaOnnxCreateOfflineStream(r->off);
		if (!s) return NULL;
		d->SherpaOnnxAcceptWaveformOffline(s, 16000, pcm, n);
		d->SherpaOnnxDecodeOfflineStream(r->off, s);
		const SherpaOnnxOfflineRecognizerResult *q = d->SherpaOnnxGetOfflineStreamResult(s);
		if (q) {
			out = _strdup(q->text ? q->text : "");
			d->SherpaOnnxDestroyOfflineRecognizerResult(q);
		}
		d->SherpaOnnxDestroyOfflineStream(s);
	}
	return out;
}

void sp_close(sp_rec *r) {
	if (r->on) r->d->SherpaOnnxDestroyOnlineRecognizer(r->on);
	if (r->off) r->d->SherpaOnnxDestroyOfflineRecognizer(r->off);
	free(r);
}

// ---------- punctuation: a token classifier, straight through ONNX Runtime ----------

struct sp_punct {
	void **ort;
	void *env, *opt, *ses, *mem;
};

typedef void *st;
enum { GetErrorMessage = 2, CreateEnv = 3, CreateSession = 7, Run = 9, CreateSessionOptions = 10, SetIntraOpNumThreads = 24,
	CreateTensorWithData = 49, GetTensorMutableData = 51, GetTensorTypeAndShape = 65, GetTensorShapeElementCount = 64,
	CreateCpuMemoryInfo = 69, ReleaseEnv = 92, ReleaseStatus = 93, ReleaseMemoryInfo = 94, ReleaseSession = 95, ReleaseValue = 96,
	ReleaseTensorTypeAndShapeInfo = 99, ReleaseSessionOptions = 100 };
#define FN(i, ret, ...) ((ret (*)(__VA_ARGS__))o[i])

static int bad(void **o, st s, char *err, int n) {
	if (!s) return 0;
	snprintf(err, (size_t)n, "%s", FN(GetErrorMessage, const char *, st)(s));
	FN(ReleaseStatus, void, st)(s);
	return 1;
}

void sp_punct_close(sp_punct *p) {
	void **o = p->ort;
	if (p->ses) FN(ReleaseSession, void, void *)(p->ses);
	if (p->opt) FN(ReleaseSessionOptions, void, void *)(p->opt);
	if (p->mem) FN(ReleaseMemoryInfo, void, void *)(p->mem);
	if (p->env) FN(ReleaseEnv, void, void *)(p->env);
	free(p);
}

sp_punct *sp_punct_open(sp_dlls *d, const char *model, char *err, int n) {
#ifdef _WIN32
	wchar_t path[1024];
	wide(model, path, 1024);
#else
	const char *path = model;
#endif
	void **o = d->ort;
	sp_punct *p = (sp_punct *)calloc(1, sizeof *p);
	p->ort = o;
	if (bad(o, FN(CreateEnv, st, int, const char *, void **)(3, "aidevance", &p->env), err, n) ||
		bad(o, FN(CreateSessionOptions, st, void **)(&p->opt), err, n) ||
		bad(o, FN(SetIntraOpNumThreads, st, void *, int)(p->opt, 1), err, n) ||
		bad(o, FN(CreateSession, st, void *, const pathchar *, void *, void **)(p->env, path, p->opt, &p->ses), err, n) ||
		bad(o, FN(CreateCpuMemoryInfo, st, int, int, void **)(0, 0, &p->mem), err, n)) {
		sp_punct_close(p);
		return NULL;
	}
	return p;
}

int sp_punct_run(sp_punct *p, const int64_t *ids, int n, int classes, int32_t *out, char *err, int errn) {
	void **o = p->ort;
	int64_t shape[2] = {1, n};
	int64_t *ones = (int64_t *)malloc((size_t)n * 8), *zeros = (int64_t *)calloc((size_t)n, 8);
	for (int i = 0; i < n; i++) ones[i] = 1;
	const int64_t *data[3] = {ids, ones, zeros};
	const char *in[3] = {"input_ids", "attention_mask", "token_type_ids"}, *res[1] = {"logits"};
	void *val[3] = {0}, *got = NULL, *info = NULL;
	float *f = NULL;
	size_t count = 0;
	int fail = 0;
	for (int i = 0; i < 3 && !fail; i++)
		fail = bad(o, FN(CreateTensorWithData, st, void *, void *, size_t, const int64_t *, size_t, int, void **)(
			p->mem, (void *)data[i], (size_t)n * 8, shape, 2, 7 /* int64 */, &val[i]), err, errn);
	if (!fail)
		fail = bad(o, FN(Run, st, void *, void *, const char *const *, void *const *, size_t, const char *const *, size_t, void **)(
			p->ses, NULL, in, val, 3, res, 1, &got), err, errn);
	if (!fail) fail = bad(o, FN(GetTensorTypeAndShape, st, void *, void **)(got, &info), err, errn);
	if (!fail) fail = bad(o, FN(GetTensorShapeElementCount, st, void *, size_t *)(info, &count), err, errn);
	if (!fail && count != (size_t)n * (size_t)classes) {
		snprintf(err, (size_t)errn, "punctuation: %zu numbers for %d tokens", count, n);
		fail = 1;
	}
	if (!fail) fail = bad(o, FN(GetTensorMutableData, st, void *, void **)(got, (void **)&f), err, errn);
	for (int i = 0; i < n && !fail; i++) {
		int best = 0;
		for (int k = 1; k < classes; k++)
			if (f[i * classes + k] > f[i * classes + best]) best = k;
		out[i] = best;
	}
	if (info) FN(ReleaseTensorTypeAndShapeInfo, void, void *)(info);
	if (got) FN(ReleaseValue, void, void *)(got);
	for (int i = 0; i < 3; i++)
		if (val[i]) FN(ReleaseValue, void, void *)(val[i]);
	free(ones);
	free(zeros);
	return fail;
}

void sp_background(int on) {
#ifdef _WIN32
	SetThreadPriority(GetCurrentThread(), on ? THREAD_PRIORITY_BELOW_NORMAL : THREAD_PRIORITY_NORMAL);
#else
	setpriority(PRIO_PROCESS, 0, on ? 10 : 0); // Linux: of the calling thread
#endif
}
