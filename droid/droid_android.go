// Package droid - the program's way to what only Android's own Java interfaces give: the microphone's permission, the work with
// the screen off, «Share». The Java side is com.aidevance.recorder.Bridge (java/, built into recorder-bridge.jar by
// build-jar.sh; the APK builder takes every jar beside a package it builds). After Pulsar Direct's droid.
package droid

/*
#include <jni.h>
#include <stdlib.h>
#include <string.h>

static jclass bridge;

static JNIEnv *attach(JavaVM *vm, int *ours) {
	JNIEnv *env = NULL;
	*ours = 0;
	if ((*vm)->GetEnv(vm, (void **)&env, JNI_VERSION_1_6) == JNI_OK) return env;
	if ((*vm)->AttachCurrentThread(vm, &env, NULL) != 0) return NULL;
	*ours = 1;
	return env;
}

static void detach(JavaVM *vm) { (*vm)->DetachCurrentThread(vm); }

static int failed(JNIEnv *env) {
	if (!(*env)->ExceptionCheck(env)) return 0;
	(*env)->ExceptionClear(env);
	return 1;
}

// load - the Bridge class through the application's own class loader (a native thread's FindClass sees only the system's).
static int load(JNIEnv *env, jobject ctx) {
	if (bridge) return 0;
	jclass cc = (*env)->GetObjectClass(env, ctx);
	jmethodID gl = (*env)->GetMethodID(env, cc, "getClassLoader", "()Ljava/lang/ClassLoader;");
	if (failed(env) || !gl) return 1;
	jobject loader = (*env)->CallObjectMethod(env, ctx, gl);
	if (failed(env) || !loader) return 2;
	jclass lc = (*env)->GetObjectClass(env, loader);
	jmethodID lm = (*env)->GetMethodID(env, lc, "loadClass", "(Ljava/lang/String;)Ljava/lang/Class;");
	if (failed(env) || !lm) return 3;
	jstring name = (*env)->NewStringUTF(env, "com.aidevance.recorder.Bridge");
	jobject c = (*env)->CallObjectMethod(env, loader, lm, name);
	if (failed(env) || !c) return 4;
	bridge = (*env)->NewGlobalRef(env, c);
	return 0;
}

// text of UTF-16: NewStringUTF takes no letters beyond the first plane as they are.
static jstring text(JNIEnv *env, const jchar *s, int n) { return (*env)->NewString(env, s, n); }

// call - static boolean name(Context, String): 1, 0, or -1 when Java threw.
static int call(JNIEnv *env, jobject ctx, const char *name, const jchar *s, int n) {
	jmethodID m = (*env)->GetStaticMethodID(env, bridge, name, "(Landroid/content/Context;Ljava/lang/String;)Z");
	if (failed(env) || !m) return -1;
	jstring js = text(env, s, n);
	jboolean ok = (*env)->CallStaticBooleanMethod(env, bridge, m, ctx, js);
	(*env)->DeleteLocalRef(env, js);
	return failed(env) ? -1 : ok ? 1 : 0;
}

// viewContext - the Activity a window's view belongs to, or NULL.
static jobject viewContext(JNIEnv *env, jobject view) {
	jmethodID m = (*env)->GetMethodID(env, (*env)->GetObjectClass(env, view), "getContext", "()Landroid/content/Context;");
	if (failed(env) || !m) return NULL;
	jobject c = (*env)->CallObjectMethod(env, view, m);
	return failed(env) ? NULL : c;
}

// lastError - Bridge.lastError() as a malloc'ed C string (or NULL).
static char *lastError(JNIEnv *env) {
	jmethodID m = (*env)->GetStaticMethodID(env, bridge, "lastError", "()Ljava/lang/String;");
	if (failed(env) || !m) return NULL;
	jstring s = (jstring)(*env)->CallStaticObjectMethod(env, bridge, m);
	if (failed(env) || !s) return NULL;
	const char *u = (*env)->GetStringUTFChars(env, s, NULL);
	char *out = u ? strdup(u) : NULL;
	if (u) (*env)->ReleaseStringUTFChars(env, s, u);
	(*env)->DeleteLocalRef(env, s);
	return out;
}

static const char *chars(JNIEnv *env, jstring s) { return (*env)->GetStringUTFChars(env, s, NULL); }
static void letGo(JNIEnv *env, jstring s, const char *u) { (*env)->ReleaseStringUTFChars(env, s, u); }
static void shorts(JNIEnv *env, jshortArray a, int n, jshort *to) { (*env)->GetShortArrayRegion(env, a, 0, n, to); }
*/
import "C"

import (
	"errors"
	"fmt"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf16"
	"unsafe"

	"gioui.org/app"
)

var (
	mu   sync.Mutex // Bridge keeps one «last answer»: a call and the reading of its answer go together
	view atomic.Uintptr
	acts = make(chan string, 8)
)

// SetView of the window (app.AndroidViewEvent); 0 - it is gone.
func SetView(v uintptr) { view.Store(v) }

// Acts - the notification's buttons that were pressed.
func Acts() <-chan string { return acts }

//export Java_com_aidevance_recorder_Bridge_act
func Java_com_aidevance_recorder_Bridge_act(env *C.JNIEnv, _ C.jclass, s C.jstring) {
	u := C.chars(env, s)
	if u == nil {
		return
	}
	what := C.GoString(u)
	C.letGo(env, s, u)
	to := acts
	if strings.HasPrefix(what, "sound-") {
		to = sounds
	}
	select {
	case to <- what:
	default:
	}
}

//export Java_com_aidevance_recorder_PhoneSound_got
func Java_com_aidevance_recorder_PhoneSound_got(env *C.JNIEnv, _ C.jclass, a C.jshortArray, n C.jint, ns C.jlong) {
	to := sink.Load()
	if to == nil || n <= 0 {
		return
	}
	b := make([]int16, int(n))
	C.shorts(env, a, C.int(n), (*C.jshort)(unsafe.Pointer(&b[0])))
	(*to)(b, time.Duration(ns))
}

// call Bridge.name(Context, arg): its answer and the words it left. window - the Context is the window's Activity.
func call(name, arg string, window bool) (ok bool, said string, err error) {
	mu.Lock()
	defer mu.Unlock()
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	vm := (*C.JavaVM)(unsafe.Pointer(app.JavaVM()))
	if vm == nil {
		return false, "", errors.New("no Java machine")
	}
	var ours C.int
	env := C.attach(vm, &ours)
	if env == nil {
		return false, "", errors.New("this thread cannot reach Java")
	}
	if ours != 0 {
		defer C.detach(vm)
	}
	ctx := C.jobject(app.AppContext())
	if r := C.load(env, ctx); r != 0 {
		return false, "", fmt.Errorf("the program's Java part is not found (%d)", int(r))
	}
	if v := view.Load(); window && v != 0 {
		if a := C.viewContext(env, C.jobject(v)); a != 0 {
			ctx = a
		}
	}
	n := C.CString(name)
	defer C.free(unsafe.Pointer(n))
	u := append(utf16.Encode([]rune(arg)), 0)
	r := C.call(env, ctx, n, (*C.jchar)(unsafe.Pointer(&u[0])), C.int(len(u)-1))
	if s := C.lastError(env); s != nil {
		said = C.GoString(s)
		C.free(unsafe.Pointer(s))
	}
	if r < 0 {
		return false, "", errors.New(name + ": " + said)
	}
	return r > 0, said, nil
}

func do(name, arg string, window bool) error {
	ok, said, err := call(name, arg, window)
	if err == nil && !ok {
		err = errors.New(said)
	}
	return err
}

// MicAllowed - the person lets the program use the microphone.
func MicAllowed() bool { ok, _, _ := call("micAllowed", "", false); return ok }

// AskStart - the system's questions about the microphone and the notification.
func AskStart() error { return do("askStart", "", true) }

// OpenAppSettings - the system's page of the program, with its permissions.
func OpenAppSettings() error { return do("openAppSettings", "", false) }

// Documents of the phone.
func Documents() string { _, s, _ := call("folder", "", false); return s }

// Zone of the phone: Go itself knows only Greenwich here.
func Zone() *time.Location {
	_, s, err := call("timeZone", "", false)
	m, bad := strconv.Atoi(s)
	if err != nil || bad != nil {
		return time.UTC
	}
	return time.FixedZone("", m*60)
}

// Button of the notification: its name, and what Acts gives when it is pressed. «stop» marks a recording.
type Button struct{ Name, Act string }

// Work goes on with the screen off: the notification says title and text; clock - since when it runs, negative - no clock.
func Work(title, text string, clock time.Duration, buttons ...Button) error {
	s := int64(-1)
	if clock >= 0 {
		s = int64(clock / time.Second)
	}
	var b []string
	for _, x := range buttons {
		b = append(b, x.Name+"="+x.Act)
	}
	one := strings.NewReplacer("\n", " ").Replace
	return do("work", one(title)+"\n"+one(text)+"\n"+strconv.FormatInt(s, 10)+"\n"+strings.Join(b, ","), false)
}

// Tell the person beside the window: a notification that goes when it is pressed.
func Tell(words string) error { return do("tell", words, false) }

// Untell - the window is open: what was told is seen there.
func Untell() { _ = do("untell", "", false) }

// Bars of the system above and below the window: of its colour, "#rrggbb".
func Bars(color string) error { return do("bars", color, true) }

// Rest - no work any more.
func Rest() error { return do("work", "", false) }

func OpenURL(u string) error { return do("openUrl", u, false) }

// View a file in what the phone opens it with.
func View(path string) error { return do("view", path, false) }

// OpenFolder in the phone's file manager.
func OpenFolder(path string) error { return do("openFolder", path, false) }

func Copy(words string) error { return do("copy", words, false) }

// Share a file, or with none the words, through the system's window.
func Share(title, words, path string) error {
	return do("share", strings.ReplaceAll(title, "\n", " ")+"\n"+path+"\n"+words, false)
}

// Mobile - the network in use is paid by the megabyte.
func Mobile() bool { ok, _, _ := call("mobile", "", false); return ok }

// Install the checked file as the program's new version. front - the window is seen, the system may ask. What becomes of it comes
// to Acts: install-held, install-no:<why>; a success ends this program.
func Install(path, version string, front bool) error {
	f := "0"
	if front {
		f = "1"
	}
	return do("install", f+"\n"+version+"\n"+path, false)
}
