// The system's «Share» for a program that is no Store app: IDataTransferManagerInterop. When its window opens, it asks us for
// what is shared (DataRequested), and we answer with a text or a file.
#undef _WIN32_WINNT
#undef NTDDI_VERSION
#define _WIN32_WINNT 0x0A00
#define NTDDI_VERSION 0x0A000006
#define COBJMACROS
#include <initguid.h>
#include <windows.h>
#include <roapi.h>
#include <winstring.h>
#include <shobjidl.h>
#include <asyncinfo.h>
#include <windows.foundation.h>
#include <windows.storage.h>
#include <windows.applicationmodel.datatransfer.h>
#include "share.h"

typedef __x_ABI_CWindows_CApplicationModel_CDataTransfer_CIDataTransferManager Manager;
typedef __x_ABI_CWindows_CApplicationModel_CDataTransfer_CIDataRequestedEventArgs Args;
typedef __x_ABI_CWindows_CApplicationModel_CDataTransfer_CIDataRequest Request;
typedef __x_ABI_CWindows_CApplicationModel_CDataTransfer_CIDataPackage Package;
typedef __x_ABI_CWindows_CApplicationModel_CDataTransfer_CIDataPackagePropertySet Properties;
typedef __x_ABI_CWindows_CStorage_CIStorageItem Item;
typedef __x_ABI_CWindows_CStorage_CIStorageFile File;
typedef __FIAsyncOperation_1_Windows__CStorage__CStorageFile FileOp;
typedef __FIIterable_1_Windows__CStorage__CIStorageItem Items;
typedef __FIIterator_1_Windows__CStorage__CIStorageItem Walk;
typedef __FITypedEventHandler_2_Windows__CApplicationModel__CDataTransfer__CDataTransferManager_Windows__CApplicationModel__CDataTransfer__CDataRequestedEventArgs Handler;
typedef __FITypedEventHandler_2_Windows__CApplicationModel__CDataTransfer__CDataTransferManager_Windows__CApplicationModel__CDataTransfer__CDataRequestedEventArgsVtbl HandlerVtbl;

// IStorageFileStatics is only named in the headers here; its first method is all that is needed.
DEFINE_GUID(IID_FileStatics, 0x5984c710, 0xdaf2, 0x43c8, 0x8b, 0xb4, 0xa4, 0xd3, 0xea, 0xcf, 0xd0, 0x3f);
typedef struct FileStatics FileStatics;
typedef struct {
	HRESULT(STDMETHODCALLTYPE *QueryInterface)(FileStatics *, REFIID, void **);
	ULONG(STDMETHODCALLTYPE *AddRef)(FileStatics *);
	ULONG(STDMETHODCALLTYPE *Release)(FileStatics *);
	HRESULT(STDMETHODCALLTYPE *GetIids)(FileStatics *, ULONG *, IID **);
	HRESULT(STDMETHODCALLTYPE *GetRuntimeClassName)(FileStatics *, HSTRING *);
	HRESULT(STDMETHODCALLTYPE *GetTrustLevel)(FileStatics *, TrustLevel *);
	HRESULT(STDMETHODCALLTYPE *GetFileFromPathAsync)(FileStatics *, HSTRING, FileOp **);
} FileStaticsVtbl;
struct FileStatics { const FileStaticsVtbl *lpVtbl; };

static HRESULT factory(const wchar_t *name, REFIID iid, void **out) {
	HSTRING s = NULL;
	HRESULT hr = WindowsCreateString(name, (UINT32)lstrlenW(name), &s);
	if (SUCCEEDED(hr)) hr = RoGetActivationFactory(s, iid, out);
	WindowsDeleteString(s);
	return hr;
}

static BOOL is(REFIID a, REFIID b) { return IsEqualGUID(a, b); }

// ---------- one file as the list the package wants ----------

typedef struct {
	Items items; // must be the first
	LONG refs;
	Item *it;
} list;

typedef struct {
	Walk walk;
	LONG refs;
	Item *it;
	BOOL past;
} walk;

static HRESULT no_iids(ULONG *n, IID **ids) { *n = 0; *ids = NULL; return S_OK; }

static HRESULT STDMETHODCALLTYPE walk_qi(Walk *t, REFIID i, void **out) {
	if (is(i, &IID_IUnknown) || is(i, &IID_IInspectable) || is(i, &IID_IAgileObject) || is(i, &IID___FIIterator_1_Windows__CStorage__CIStorageItem)) {
		InterlockedIncrement(&((walk *)t)->refs);
		*out = t;
		return S_OK;
	}
	*out = NULL;
	return E_NOINTERFACE;
}
static ULONG STDMETHODCALLTYPE walk_ref(Walk *t) { return (ULONG)InterlockedIncrement(&((walk *)t)->refs); }
static ULONG STDMETHODCALLTYPE walk_drop(Walk *t) {
	walk *w = (walk *)t;
	LONG n = InterlockedDecrement(&w->refs);
	if (!n) {
		w->it->lpVtbl->Release(w->it);
		free(w);
	}
	return (ULONG)n;
}
static HRESULT STDMETHODCALLTYPE walk_iids(Walk *t, ULONG *n, IID **ids) { return no_iids(n, ids); }
static HRESULT STDMETHODCALLTYPE walk_name(Walk *t, HSTRING *s) { *s = NULL; return S_OK; }
static HRESULT STDMETHODCALLTYPE walk_trust(Walk *t, TrustLevel *l) { *l = BaseTrust; return S_OK; }
static HRESULT STDMETHODCALLTYPE walk_cur(Walk *t, Item **v) {
	walk *w = (walk *)t;
	*v = NULL;
	if (w->past) return E_BOUNDS;
	w->it->lpVtbl->AddRef(w->it);
	*v = w->it;
	return S_OK;
}
static HRESULT STDMETHODCALLTYPE walk_has(Walk *t, boolean *v) { *v = !((walk *)t)->past; return S_OK; }
static HRESULT STDMETHODCALLTYPE walk_next(Walk *t, boolean *v) { ((walk *)t)->past = TRUE; *v = FALSE; return S_OK; }
static HRESULT STDMETHODCALLTYPE walk_many(Walk *t, UINT32 n, Item **v, UINT32 *got) {
	walk *w = (walk *)t;
	*got = 0;
	if (n && !w->past) {
		walk_cur(t, v);
		w->past = TRUE;
		*got = 1;
	}
	return S_OK;
}
static const __FIIterator_1_Windows__CStorage__CIStorageItemVtbl walk_vtbl = {walk_qi, walk_ref, walk_drop, walk_iids, walk_name, walk_trust,
	walk_cur, walk_has, walk_next, walk_many};

static HRESULT STDMETHODCALLTYPE list_qi(Items *t, REFIID i, void **out) {
	if (is(i, &IID_IUnknown) || is(i, &IID_IInspectable) || is(i, &IID_IAgileObject) || is(i, &IID___FIIterable_1_Windows__CStorage__CIStorageItem)) {
		InterlockedIncrement(&((list *)t)->refs);
		*out = t;
		return S_OK;
	}
	*out = NULL;
	return E_NOINTERFACE;
}
static ULONG STDMETHODCALLTYPE list_ref(Items *t) { return (ULONG)InterlockedIncrement(&((list *)t)->refs); }
static ULONG STDMETHODCALLTYPE list_drop(Items *t) {
	list *l = (list *)t;
	LONG n = InterlockedDecrement(&l->refs);
	if (!n) {
		l->it->lpVtbl->Release(l->it);
		free(l);
	}
	return (ULONG)n;
}
static HRESULT STDMETHODCALLTYPE list_iids(Items *t, ULONG *n, IID **ids) { return no_iids(n, ids); }
static HRESULT STDMETHODCALLTYPE list_name(Items *t, HSTRING *s) { *s = NULL; return S_OK; }
static HRESULT STDMETHODCALLTYPE list_trust(Items *t, TrustLevel *l) { *l = BaseTrust; return S_OK; }
static HRESULT STDMETHODCALLTYPE list_first(Items *t, Walk **v) {
	walk *w = (walk *)calloc(1, sizeof *w);
	if (!w) return E_OUTOFMEMORY;
	w->walk.lpVtbl = (void *)&walk_vtbl;
	w->refs = 1;
	w->it = ((list *)t)->it;
	w->it->lpVtbl->AddRef(w->it);
	*v = &w->walk;
	return S_OK;
}
static const __FIIterable_1_Windows__CStorage__CIStorageItemVtbl list_vtbl = {list_qi, list_ref, list_drop, list_iids, list_name, list_trust, list_first};

// ---------- the answer to «what is shared» ----------

typedef struct {
	Handler h; // must be the first
	LONG refs;
	HSTRING title, text;
	Item *it;
} answer;

static HRESULT fill(answer *a, Package *p) {
	Properties *ps = NULL;
	HRESULT hr = p->lpVtbl->get_Properties(p, &ps);
	if (SUCCEEDED(hr)) {
		hr = ps->lpVtbl->put_Title(ps, a->title);
		ps->lpVtbl->Release(ps);
	}
	if (SUCCEEDED(hr) && a->text) hr = p->lpVtbl->SetText(p, a->text);
	if (SUCCEEDED(hr) && a->it) {
		list *l = (list *)calloc(1, sizeof *l);
		if (!l) return E_OUTOFMEMORY;
		l->items.lpVtbl = (void *)&list_vtbl;
		l->refs = 1;
		l->it = a->it;
		a->it->lpVtbl->AddRef(a->it);
		hr = p->lpVtbl->SetStorageItemsReadOnly(p, &l->items);
		list_drop(&l->items);
	}
	return hr;
}

static HRESULT STDMETHODCALLTYPE ans_qi(Handler *t, REFIID i, void **out) {
	if (is(i, &IID_IUnknown) || is(i, &IID_IAgileObject) ||
		is(i, &IID___FITypedEventHandler_2_Windows__CApplicationModel__CDataTransfer__CDataTransferManager_Windows__CApplicationModel__CDataTransfer__CDataRequestedEventArgs)) {
		InterlockedIncrement(&((answer *)t)->refs);
		*out = t;
		return S_OK;
	}
	*out = NULL;
	return E_NOINTERFACE;
}
static ULONG STDMETHODCALLTYPE ans_ref(Handler *t) { return (ULONG)InterlockedIncrement(&((answer *)t)->refs); }
static ULONG STDMETHODCALLTYPE ans_drop(Handler *t) {
	answer *a = (answer *)t;
	LONG n = InterlockedDecrement(&a->refs);
	if (!n) {
		WindowsDeleteString(a->title);
		WindowsDeleteString(a->text);
		if (a->it) a->it->lpVtbl->Release(a->it);
		free(a);
	}
	return (ULONG)n;
}
static volatile LONG asked, answered; // how many times the window has asked, and what it was told last
LONG share_asked(HRESULT *hr) { *hr = (HRESULT)answered; return asked; }

static HRESULT STDMETHODCALLTYPE ans_invoke(Handler *t, Manager *m, Args *args) {
	Request *r = NULL;
	Package *p = NULL;
	HRESULT hr = args->lpVtbl->get_Request(args, &r);
	if (FAILED(hr)) return hr;
	hr = r->lpVtbl->get_Data(r, &p);
	if (SUCCEEDED(hr)) {
		hr = fill((answer *)t, p);
		p->lpVtbl->Release(p);
	}
	r->lpVtbl->Release(r);
	InterlockedExchange(&answered, (LONG)hr);
	InterlockedIncrement(&asked);
	return hr;
}
static const HandlerVtbl ans_vtbl = {ans_qi, ans_ref, ans_drop, ans_invoke};

// new_answer takes the file over.
static answer *new_answer(const wchar_t *title, const wchar_t *text, void *file) {
	answer *a = (answer *)calloc(1, sizeof *a);
	a->h.lpVtbl = (void *)&ans_vtbl;
	a->refs = 1;
	a->it = (Item *)file;
	WindowsCreateString(title, (UINT32)lstrlenW(title), &a->title);
	if (text) WindowsCreateString(text, (UINT32)lstrlenW(text), &a->text);
	return a;
}

// ---------- what Go calls ----------

static CO_MTA_USAGE_COOKIE mta; // the threads that are nobody's have COM while the program lives
static INIT_ONCE once = INIT_ONCE_STATIC_INIT;
static BOOL CALLBACK begin(PINIT_ONCE o, PVOID p, PVOID *c) { return SUCCEEDED(CoIncrementMTAUsage(&mta)); }

void *share_file(const wchar_t *path, HRESULT *hr) {
	InitOnceExecuteOnce(&once, begin, NULL, NULL);
	FileStatics *st = NULL;
	FileOp *op = NULL;
	IAsyncInfo *info = NULL;
	File *f = NULL;
	Item *it = NULL;
	HSTRING s = NULL;
	*hr = factory(L"Windows.Storage.StorageFile", &IID_FileStatics, (void **)&st);
	if (SUCCEEDED(*hr)) *hr = WindowsCreateString(path, (UINT32)lstrlenW(path), &s);
	if (SUCCEEDED(*hr)) *hr = st->lpVtbl->GetFileFromPathAsync(st, s, &op);
	if (SUCCEEDED(*hr)) *hr = op->lpVtbl->QueryInterface(op, &IID_IAsyncInfo, (void **)&info);
	if (SUCCEEDED(*hr)) {
		AsyncStatus now = Started;
		for (int i = 0; i < 500 && now == Started; i++) { // 10 s
			if (i) Sleep(20);
			if (FAILED(info->lpVtbl->get_Status(info, &now))) break;
		}
		if (now == Completed) *hr = op->lpVtbl->GetResults(op, &f);
		else if (now != Error || FAILED(info->lpVtbl->get_ErrorCode(info, hr)) || SUCCEEDED(*hr)) *hr = HRESULT_FROM_WIN32(ERROR_TIMEOUT);
	}
	if (SUCCEEDED(*hr) && !f) *hr = E_POINTER;
	if (SUCCEEDED(*hr)) *hr = f->lpVtbl->QueryInterface(f, &IID___x_ABI_CWindows_CStorage_CIStorageItem, (void **)&it);
	if (f) f->lpVtbl->Release(f);
	if (info) info->lpVtbl->Release(info);
	if (op) op->lpVtbl->Release(op);
	if (st) st->lpVtbl->Release(st);
	WindowsDeleteString(s);
	return it;
}

void share_drop(void *file) {
	if (file) ((Item *)file)->lpVtbl->Release((Item *)file);
}

// the manager of the window and our last answer: a new one takes its place
static Manager *mgr;
static EventRegistrationToken token;

HRESULT share_show(ULONG_PTR hwnd, const wchar_t *title, const wchar_t *text, void *file) {
	RoInitialize(RO_INIT_SINGLETHREADED); // the window's thread; again or otherwise - it is as it is
	answer *a = new_answer(title, text, file);
	IDataTransferManagerInterop *in = NULL;
	HRESULT hr = factory(RuntimeClass_Windows_ApplicationModel_DataTransfer_DataTransferManager, &IID_IDataTransferManagerInterop, (void **)&in);
	if (SUCCEEDED(hr) && !mgr)
		hr = IDataTransferManagerInterop_GetForWindow(in, (HWND)hwnd, &IID___x_ABI_CWindows_CApplicationModel_CDataTransfer_CIDataTransferManager, (void **)&mgr);
	if (SUCCEEDED(hr)) {
		if (token.value) mgr->lpVtbl->remove_DataRequested(mgr, token);
		token.value = 0;
		hr = mgr->lpVtbl->add_DataRequested(mgr, &a->h, &token);
	}
	if (SUCCEEDED(hr)) hr = IDataTransferManagerInterop_ShowShareUIForWindow(in, (HWND)hwnd);
	if (in) IDataTransferManagerInterop_Release(in);
	ans_drop(&a->h);
	return hr;
}

HRESULT share_probe(const wchar_t *title, const wchar_t *text, void *file, int *has_text, int *files, wchar_t *name, int n) {
	InitOnceExecuteOnce(&once, begin, NULL, NULL);
	*has_text = *files = 0;
	answer *a = new_answer(title, text, file);
	IInspectable *o = NULL;
	Package *p = NULL;
	HSTRING s = NULL;
	const wchar_t *cls = L"Windows.ApplicationModel.DataTransfer.DataPackage";
	WindowsCreateString(cls, (UINT32)lstrlenW(cls), &s);
	HRESULT hr = RoActivateInstance(s, &o);
	WindowsDeleteString(s);
	if (SUCCEEDED(hr)) hr = o->lpVtbl->QueryInterface(o, &IID___x_ABI_CWindows_CApplicationModel_CDataTransfer_CIDataPackage, (void **)&p);
	if (SUCCEEDED(hr)) hr = fill(a, p);
	__x_ABI_CWindows_CApplicationModel_CDataTransfer_CIDataPackageView *v = NULL;
	if (SUCCEEDED(hr)) hr = p->lpVtbl->GetView(p, &v);
	if (SUCCEEDED(hr)) {
		const wchar_t *kinds[] = {L"Text", L"Shell IDList Array", L"StorageItems"};
		for (int i = 0; i < 3; i++) {
			boolean has = 0;
			WindowsCreateString(kinds[i], (UINT32)lstrlenW(kinds[i]), &s);
			if (SUCCEEDED(v->lpVtbl->Contains(v, s, &has)) && has) *(i ? files : has_text) = 1;
			WindowsDeleteString(s);
		}
		v->lpVtbl->Release(v);
	}
	if (SUCCEEDED(hr) && a->it && SUCCEEDED(a->it->lpVtbl->get_Path(a->it, &s))) {
		lstrcpynW(name, WindowsGetStringRawBuffer(s, NULL), n);
		WindowsDeleteString(s);
	}
	if (p) p->lpVtbl->Release(p);
	if (o) o->lpVtbl->Release(o);
	ans_drop(&a->h);
	return hr;
}
