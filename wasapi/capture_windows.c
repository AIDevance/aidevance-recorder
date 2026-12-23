// WASAPI capture for recordings: the DEFAULT microphone, or the default speakers' own sound (loopback); shared mode, one
// channel of floats at 48 kHz - Windows converts. Read by polling: a loopback stream has no events while nothing plays.
// One thread opens, reads and closes a cap.
#define COBJMACROS
#include <initguid.h>
#include <windows.h>
#include <mmdeviceapi.h>
#include <audioclient.h>
#include <endpointvolume.h>
#include <functiondiscoverykeys_devpkey.h>
#include <propsys.h>
#include <mmreg.h>
#include <stdlib.h>
#include <string.h>
#include "capture.h"

struct cap {
	int loopback, coinit;
	IMMDeviceEnumerator *en;
	IMMDevice *dev;
	IAudioClient *ac;
	IAudioCaptureClient *cc;
	IAudioEndpointVolume *vol;
	WCHAR id[256];
	WCHAR name[128];
};

long long cap_now(void) {
	LARGE_INTEGER f, c;
	QueryPerformanceFrequency(&f);
	QueryPerformanceCounter(&c);
	return c.QuadPart / f.QuadPart * 10000000 + c.QuadPart % f.QuadPart * 10000000 / f.QuadPart;
}

static HRESULT standard(cap *c, IMMDevice **dev) {
	return IMMDeviceEnumerator_GetDefaultAudioEndpoint(c->en, c->loopback ? eRender : eCapture, eConsole, dev);
}

void cap_close(cap *c) {
	if (!c) return;
	if (c->ac) IAudioClient_Stop(c->ac);
	if (c->cc) IAudioCaptureClient_Release(c->cc);
	if (c->vol) IAudioEndpointVolume_Release(c->vol);
	if (c->ac) IAudioClient_Release(c->ac);
	if (c->dev) IMMDevice_Release(c->dev);
	if (c->en) IMMDeviceEnumerator_Release(c->en);
	if (c->coinit) CoUninitialize();
	free(c);
}

cap *cap_open(int loopback, long *out) {
	cap *c = (cap *)calloc(1, sizeof(cap));
	HRESULT hr = E_OUTOFMEMORY;
	if (!c) goto bad;
	c->loopback = loopback;
	c->coinit = SUCCEEDED(CoInitializeEx(NULL, COINIT_MULTITHREADED));
	hr = CoCreateInstance(&CLSID_MMDeviceEnumerator, NULL, CLSCTX_ALL, &IID_IMMDeviceEnumerator, (void **)&c->en);
	if (FAILED(hr)) goto bad;
	hr = standard(c, &c->dev);
	if (FAILED(hr)) goto bad;
	LPWSTR id = NULL;
	if (SUCCEEDED(IMMDevice_GetId(c->dev, &id)) && id) {
		wcsncpy(c->id, id, 255);
		CoTaskMemFree(id);
	}
	IPropertyStore *ps = NULL;
	if (SUCCEEDED(IMMDevice_OpenPropertyStore(c->dev, STGM_READ, &ps))) {
		PROPVARIANT v;
		PropVariantInit(&v);
		if (SUCCEEDED(IPropertyStore_GetValue(ps, &PKEY_Device_FriendlyName, &v)) && v.vt == VT_LPWSTR && v.pwszVal)
			wcsncpy(c->name, v.pwszVal, 127);
		PropVariantClear(&v);
		IPropertyStore_Release(ps);
	}
	if (FAILED(IMMDevice_Activate(c->dev, &IID_IAudioEndpointVolume, CLSCTX_ALL, NULL, (void **)&c->vol))) c->vol = NULL;
	hr = IMMDevice_Activate(c->dev, &IID_IAudioClient, CLSCTX_ALL, NULL, (void **)&c->ac);
	if (FAILED(hr)) goto bad;
	WAVEFORMATEX wf;
	memset(&wf, 0, sizeof wf);
	wf.wFormatTag = WAVE_FORMAT_IEEE_FLOAT;
	wf.nChannels = 1;
	wf.nSamplesPerSec = 48000;
	wf.wBitsPerSample = 32;
	wf.nBlockAlign = 4;
	wf.nAvgBytesPerSec = 48000 * 4;
	hr = IAudioClient_Initialize(c->ac, AUDCLNT_SHAREMODE_SHARED,
		(loopback ? AUDCLNT_STREAMFLAGS_LOOPBACK : 0) | AUDCLNT_STREAMFLAGS_AUTOCONVERTPCM |
			AUDCLNT_STREAMFLAGS_SRC_DEFAULT_QUALITY,
		10000000 /* 1 s: a busy computer does not lose sound */, 0, &wf, NULL);
	if (FAILED(hr)) goto bad;
	hr = IAudioClient_GetService(c->ac, &IID_IAudioCaptureClient, (void **)&c->cc);
	if (FAILED(hr)) goto bad;
	hr = IAudioClient_Start(c->ac);
	if (FAILED(hr)) goto bad;
	*out = S_OK;
	return c;
bad:
	cap_close(c);
	*out = hr;
	return NULL;
}

int cap_next(cap *c, float *out, int max, long long *t) {
	UINT32 n = 0;
	HRESULT hr = IAudioCaptureClient_GetNextPacketSize(c->cc, &n);
	if (FAILED(hr)) return -1;
	if (n == 0) return 0;
	BYTE *data;
	DWORD flags = 0;
	UINT64 qpc = 0;
	hr = IAudioCaptureClient_GetBuffer(c->cc, &data, &n, &flags, NULL, &qpc);
	if (hr == AUDCLNT_S_BUFFER_EMPTY) return 0;
	if (FAILED(hr)) return -1;
	int k = (int)n < max ? (int)n : max;
	if (flags & AUDCLNT_BUFFERFLAGS_SILENT) memset(out, 0, (size_t)k * 4);
	else memcpy(out, data, (size_t)k * 4);
	IAudioCaptureClient_ReleaseBuffer(c->cc, n);
	long long now = cap_now(), at = (long long)qpc;
	// a driver without a time, or with a wrong one: the block has just ended
	if ((flags & AUDCLNT_BUFFERFLAGS_TIMESTAMP_ERROR) || at <= 0 || at > now || now - at > 20000000)
		at = now - (long long)n * 10000000 / 48000;
	*t = at;
	return k;
}

void cap_name(cap *c, wchar_t *out, int n) {
	wcsncpy(out, c->name, (size_t)n - 1);
	out[n - 1] = 0;
}

int cap_muted(cap *c) {
	BOOL m = FALSE;
	return c->vol && SUCCEEDED(IAudioEndpointVolume_GetMute(c->vol, &m)) && m;
}

int cap_moved(cap *c) {
	IMMDevice *d = NULL;
	LPWSTR id = NULL;
	if (FAILED(standard(c, &d))) return 1;
	int diff = SUCCEEDED(IMMDevice_GetId(d, &id)) && id && wcsncmp(id, c->id, 255) != 0;
	if (id) CoTaskMemFree(id);
	IMMDevice_Release(d);
	return diff;
}
