#include <stdio.h>
#include <windows.h>

typedef void *(__cdecl *load_fn)(void *, void *, void *, void *, void *,
                                 void *, void *, void *);

int main(void)
{
    HMODULE h;
    load_fn load;
    void *result;

    h = LoadLibraryA("auth_stub.dll");
    if (!h) {
        printf("LoadLibrary failed: %lu\n", (unsigned long)GetLastError());
        return 1;
    }

    load = (load_fn)GetProcAddress(h, "Load");
    printf("module=%p Load=%p\n", (void *)h, (void *)load);
    if (!load) {
        printf("GetProcAddress failed: %lu\n", (unsigned long)GetLastError());
        return 1;
    }

    result = load(NULL, NULL, NULL, NULL, NULL, NULL, NULL, NULL);
    printf("Load returned %p\n", result);
    return 0;
}
