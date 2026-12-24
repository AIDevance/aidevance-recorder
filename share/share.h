#ifndef AIDEVANCE_SHARE_H
#define AIDEVANCE_SHARE_H
#include <windows.h>

// share_file - a file as the system's share window takes it. On any thread but the window's: it waits. NULL - *hr says why.
void *share_file(const wchar_t *path, HRESULT *hr);
void share_drop(void *file);

// share_show - the system's share window over hwnd, on its thread; a text or a file. The file is taken over.
HRESULT share_show(ULONG_PTR hwnd, const wchar_t *title, const wchar_t *text, void *file);

// share_asked - how many times a share window has asked for what is shared; *hr - what came of the last answer: tests.
LONG share_asked(HRESULT *hr);

// share_probe - what the share window would get from our answer to it, with no window: tests.
HRESULT share_probe(const wchar_t *title, const wchar_t *text, void *file, int *has_text, int *files, wchar_t *name, int n);
#endif
