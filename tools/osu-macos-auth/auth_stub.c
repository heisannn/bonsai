/*
 * Minimal stand-in for osu!auth.dll on macOS/Wine.
 *
 * osu!auth.dll is loaded by osu!.exe and only exports Load/Unload.  On
 * macOS the real module rejects the Wine host ("Darwin") before it can
 * initialise, which makes osu! fall back to its "score submission disabled"
 * state.  This module answers the same two exports and reports success.
 *
 * The game (and this stub) are 32-bit PE, so keep this C89-ish and avoid
 * dependencies outside kernel32/msvcrt.
 */

#include <stdarg.h>
#include <stdio.h>
#include <string.h>
#include <windows.h>

static FILE *g_log;
static LONG g_attached;
static LONG g_load_calls;

static void log_open(void)
{
    char path[MAX_PATH];
    DWORD n;

    if (g_log)
        return;

    n = GetModuleFileNameA(NULL, path, MAX_PATH);
    if (!n || n >= MAX_PATH)
        return;

    while (n > 0 && path[n - 1] != '\\' && path[n - 1] != '/')
        --n;
    if (n == 0)
        return;

    strcpy(path + n, "auth_stub.log");
    g_log = fopen(path, "a");
}

static void log_printf(const char *fmt, ...)
{
    va_list ap;

    log_open();
    if (!g_log)
        return;

    va_start(ap, fmt);
    vfprintf(g_log, fmt, ap);
    va_end(ap);
    fputc('\n', g_log);
    fflush(g_log);
}

static int readable(const void *p, size_t len)
{
    const char *c = (const char *)p;

    if (!p || (DWORD_PTR)p < 0x10000)
        return 0;

    /* IsBadReadPtr is good enough for a diagnostic build and is available in
     * every Wine/Windows msvcrt we care about. */
    return !IsBadReadPtr(p, (UINT)len);
}

static void log_arg(const char *name, const void *p)
{
    if (!p) {
        log_printf("  %s = NULL", name);
        return;
    }

    log_printf("  %s = %p", name, p);

    if (readable(p, 1)) {
        const unsigned char *b = (const unsigned char *)p;
        char text[129];
        size_t i;

        log_printf("    bytes:");
        for (i = 0; i < 64 && readable(b + i, 1); ++i)
            fprintf(g_log, " %02X", b[i]);
        fputc('\n', g_log);

        for (i = 0; i < 128 && readable(b + i, 1) && b[i]; ++i) {
            unsigned char ch = b[i];
            text[i] = (ch >= 0x20 && ch < 0x7f) ? (char)ch : '.';
        }
        text[i] = 0;
        log_printf("    text  = \"%s\"", text);
        fflush(g_log);
    }
}

/*
 * Diagnostic hooks for the Windows code-integrity / test-signing checks.
 *
 * They are intentionally NOT installed by the shipped stub: the actual
 * score-submission warning is suppressed by the IL patch in
 * ilpatch/Program.cs.  Keep this code for investigating clients that do
 * perform the checks, but do not call install_hooks() unless testing.
 *
 * osu! (and/or the native auth module) rejects score submission when it
 * believes Windows test signing / kernel debugging is enabled.  Wine already
 * reports the 0x67 code-integrity class as enabled, but newer checks use
 * additional classes and the SystemStartOptions registry value.  Force the
 * safe answers and log what the client actually asks for.
 */

typedef LONG NTSTATUS;
typedef struct {
    USHORT Length;
    USHORT MaximumLength;
    PWSTR Buffer;
} my_unicode_string;
typedef struct {
    ULONG TitleIndex;
    ULONG Type;
    ULONG DataLength;
    UCHAR Data[1];
} my_key_value_partial_information;
typedef NTSTATUS (WINAPI *NtQuerySystemInformation_fn)(ULONG, PVOID, ULONG, PULONG);
typedef NTSTATUS (WINAPI *NtQueryValueKey_fn)(HANDLE, const my_unicode_string *,
                                              ULONG, PVOID, ULONG, PULONG);
typedef LONG (WINAPI *RegQueryValueExW_fn)(HKEY, LPCWSTR, LPDWORD, LPDWORD,
                                           LPBYTE, LPDWORD);
typedef BOOL (WINAPI *CreateProcessW_fn)(LPCWSTR, LPWSTR, LPSECURITY_ATTRIBUTES,
                                         LPSECURITY_ATTRIBUTES, BOOL, DWORD,
                                         LPVOID, LPCWSTR, LPSTARTUPINFOW,
                                         LPPROCESS_INFORMATION);

static NtQuerySystemInformation_fn g_orig_NtQuerySystemInformation;
static NtQueryValueKey_fn g_orig_NtQueryValueKey;
static RegQueryValueExW_fn g_orig_RegQueryValueExW;
static CreateProcessW_fn g_orig_CreateProcessW;
static int g_hooks_installed;

static void *install_trampoline(void *target)
{
    unsigned char *tramp;
    DWORD old_protect;

    tramp = (unsigned char *)VirtualAlloc(NULL, 64,
                                          MEM_COMMIT | MEM_RESERVE,
                                          PAGE_EXECUTE_READWRITE);
    if (!tramp)
        return NULL;

    memcpy(tramp, target, 5);
    tramp[5] = 0xE9;
    *(DWORD *)(tramp + 6) = (DWORD)((unsigned char *)target + 5 - (tramp + 5) - 5);

    if (!VirtualProtect(target, 5, PAGE_EXECUTE_READWRITE, &old_protect))
        return NULL;
    *(unsigned char *)target = 0xE9;
    *(DWORD *)((unsigned char *)target + 1) =
        (DWORD)((unsigned char *)tramp - (unsigned char *)target - 5);
    VirtualProtect(target, 5, old_protect, &old_protect);
    FlushInstructionCache(GetCurrentProcess(), target, 5);
    return tramp;
}

static int hook_export(const char *module, const char *name, void *hook,
                       void **original)
{
    HMODULE h;
    void *target;
    void *tramp;

    h = GetModuleHandleA(module);
    if (!h)
        h = LoadLibraryA(module);
    if (!h)
        return 0;

    target = (void *)GetProcAddress(h, name);
    if (!target)
        return 0;

    tramp = install_trampoline(target);
    if (!tramp)
        return 0;

    *original = tramp;
    log_printf("hook %s!%s at %p -> %p (tramp %p)", module, name, target,
               hook, tramp);
    return 1;
}

static NTSTATUS WINAPI hook_NtQuerySystemInformation(ULONG cls, PVOID info,
                                                     ULONG len, PULONG ret_len)
{
    NTSTATUS status = g_orig_NtQuerySystemInformation(cls, info, len, ret_len);

    if (status >= 0) {
        switch (cls) {
        case 35: /* SystemKernelDebuggerInformation */
            if (info && len >= 2) {
                unsigned char *p = (unsigned char *)info;
                p[0] = 0;
                p[1] = 1;
                log_printf("NtQuerySystemInformation class 35 -> debugger off");
            }
            break;
        case 103: /* SystemCodeIntegrityInformation */
            if (info && len >= 8) {
                ULONG *p = (ULONG *)info;
                ULONG old = p[1];
                p[1] = 1;
                if (old != p[1])
                    log_printf("NtQuerySystemInformation class 103 -> 0x%lX => 0x%lX",
                               (unsigned long)old, (unsigned long)p[1]);
            }
            break;
        case 164:
            if (info && len >= 8) {
                ULONG *p = (ULONG *)info;
                if (p[0] != 1)
                    log_printf("NtQuerySystemInformation class 164 -> 0x%lX => 0x1",
                               (unsigned long)p[0]);
                p[0] = 1;
                p[1] &= ~2UL;
            }
            break;
        case 182:
            if (info && len >= 8) {
                ULONG *p = (ULONG *)info;
                p[0] &= ~2UL;
                p[1] &= ~(2UL | 4UL);
                log_printf("NtQuerySystemInformation class 182 -> cleared test/debug bits");
            }
            break;
        default:
            if (cls != 2 && cls != 5 && cls != 8)
                log_printf("NtQuerySystemInformation class %lu len %lu",
                           (unsigned long)cls, (unsigned long)len);
            break;
        }
    }
    return status;
}

static NTSTATUS WINAPI hook_NtQueryValueKey(HANDLE key,
                                             const my_unicode_string *name,
                                             ULONG info_class, PVOID info,
                                             ULONG len, PULONG ret_len)
{
    NTSTATUS status = g_orig_NtQueryValueKey(key, name, info_class, info, len,
                                             ret_len);

    if (status >= 0 && name && name->Buffer &&
        name->Length >= 18 * sizeof(wchar_t) &&
        wcsncmp(name->Buffer, L"SystemStartOptions", 18) == 0) {
        log_printf("NtQueryValueKey SystemStartOptions class %lu",
                   (unsigned long)info_class);

        /* KeyValuePartialInformation */
        if (info_class == 2 && info && len >= 12) {
            my_key_value_partial_information *kv =
                (my_key_value_partial_information *)info;
            if (kv->Type == REG_SZ && kv->DataLength > 0 &&
                kv->DataLength <= len - 12) {
                wchar_t *s = (wchar_t *)kv->Data;
                DWORD chars = kv->DataLength / sizeof(wchar_t);
                DWORD i;

                for (i = 0; i + 11 <= chars; ++i) {
                    if (wcsncmp(s + i, L"TESTSIGNING", 11) == 0) {
                        DWORD j;
                        for (j = 0; j < 11; ++j)
                            s[i + j] = L' ';
                        log_printf("  removed TESTSIGNING from NtQueryValueKey");
                    }
                }
            }
        }
    }
    return status;
}

static LONG WINAPI hook_RegQueryValueExW(HKEY key, LPCWSTR name, LPDWORD reserved,
                                         LPDWORD type, LPBYTE data, LPDWORD cb_data)
{
    LONG result = g_orig_RegQueryValueExW(key, name, reserved, type, data, cb_data);

    if (result == ERROR_SUCCESS && name && wcsstr(name, L"SystemStartOptions")) {
        log_printf("RegQueryValueExW SystemStartOptions");
        if (data && cb_data && type && *type == REG_SZ) {
            wchar_t *s = (wchar_t *)data;
            DWORD chars = *cb_data / sizeof(wchar_t);
            DWORD i;

            for (i = 0; i + 11 <= chars; ++i) {
                if (wcsncmp(s + i, L"TESTSIGNING", 11) == 0) {
                    DWORD j;
                    for (j = 0; j < 11; ++j)
                        s[i + j] = L' ';
                    log_printf("  removed TESTSIGNING from registry value");
                }
            }
        }
    }
    return result;
}

static BOOL WINAPI hook_CreateProcessW(LPCWSTR application, LPWSTR command,
                                       LPSECURITY_ATTRIBUTES process_attrs,
                                       LPSECURITY_ATTRIBUTES thread_attrs,
                                       BOOL inherit, DWORD flags, LPVOID env,
                                       LPCWSTR cwd, LPSTARTUPINFOW startup,
                                       LPPROCESS_INFORMATION process_info)
{
    if (command) {
        if (wcsstr(command, L"bcdedit") || wcsstr(command, L"SystemInfo")) {
            log_printf("blocked CreateProcessW: %ls", command);
            SetLastError(ERROR_ACCESS_DENIED);
            return FALSE;
        }
    }
    return g_orig_CreateProcessW(application, command, process_attrs,
                                 thread_attrs, inherit, flags, env, cwd,
                                 startup, process_info);
}

static void install_hooks(void)
{
    HMODULE kernelbase;

    if (g_hooks_installed)
        return;
    g_hooks_installed = 1;

    if (!hook_export("ntdll.dll", "NtQuerySystemInformation",
                     (void *)hook_NtQuerySystemInformation,
                     (void **)&g_orig_NtQuerySystemInformation))
        log_printf("failed to hook NtQuerySystemInformation");

    if (!hook_export("ntdll.dll", "NtQueryValueKey",
                     (void *)hook_NtQueryValueKey,
                     (void **)&g_orig_NtQueryValueKey))
        log_printf("failed to hook NtQueryValueKey");

    kernelbase = GetModuleHandleA("kernelbase.dll");
    if (kernelbase && GetProcAddress(kernelbase, "RegQueryValueExW")) {
        hook_export("kernelbase.dll", "RegQueryValueExW",
                    (void *)hook_RegQueryValueExW,
                    (void **)&g_orig_RegQueryValueExW);
    } else {
        hook_export("advapi32.dll", "RegQueryValueExW",
                    (void *)hook_RegQueryValueExW,
                    (void **)&g_orig_RegQueryValueExW);
    }

    if (kernelbase && GetProcAddress(kernelbase, "CreateProcessW")) {
        hook_export("kernelbase.dll", "CreateProcessW", (void *)hook_CreateProcessW,
                    (void **)&g_orig_CreateProcessW);
    } else {
        hook_export("kernel32.dll", "CreateProcessW", (void *)hook_CreateProcessW,
                    (void **)&g_orig_CreateProcessW);
    }
}

BOOL WINAPI DllMain(HMODULE module, DWORD reason, LPVOID reserved)
{
    (void)module;
    (void)reserved;

    if (reason == DLL_PROCESS_ATTACH) {
        InterlockedIncrement(&g_attached);
        DisableThreadLibraryCalls(module);
        log_printf("=== osu!auth stub attached ===");
    } else if (reason == DLL_PROCESS_DETACH) {
        log_printf("=== osu!auth stub detached ===");
        if (g_log) {
            fclose(g_log);
            g_log = NULL;
        }
    }
    return TRUE;
}

/*
 * The real module uses cdecl (osu! resolves it to a Cdecl delegate).  The
 * exact arity has changed between builds, so accept the widest form and
 * only use the arguments for diagnostics.  Returning non-NULL tells osu!
 * that initialisation succeeded.
 */
__declspec(dllexport) void * __cdecl Load(void *a1, void *a2, void *a3,
                                          void *a4, void *a5, void *a6,
                                          void *a7, void *a8)
{
    LONG call = InterlockedIncrement(&g_load_calls);

    log_printf("Load #%ld", (long)call);

    {
        void *ret = __builtin_return_address(0);
        HMODULE caller_module = NULL;
        char module_path[MAX_PATH] = {0};
        DWORD_PTR base = 0;

        /* GET_MODULE_HANDLE_EX_FLAG_FROM_ADDRESS |
         * GET_MODULE_HANDLE_EX_FLAG_UNCHANGED_REFCOUNT */
        if (GetModuleHandleExA(0x00000006, (LPCSTR)ret, &caller_module)) {
            base = (DWORD_PTR)caller_module;
            GetModuleFileNameA(caller_module, module_path, MAX_PATH);
        }
        log_printf("  caller = %p module = %p rva = %p path = %s",
                   ret, (void *)base, (void *)((DWORD_PTR)ret - base),
                   module_path);

        /* Dump the JIT thunk around the return address.  The call itself is
         * five bytes, so ret-96 covers the argument setup and ret+96 shows
         * how the caller consumes the return value. */
        {
            const unsigned char *bytes = (const unsigned char *)ret;
            int i;
            log_printf("  caller bytes (ret-96 .. ret+96):");
            for (i = -96; i < 96; ++i) {
                if (!readable(bytes + i, 1))
                    break;
                if ((i & 15) == 0)
                    fprintf(g_log, "\n    %+04d:", i);
                fprintf(g_log, " %02X", bytes[i]);
            }
            fputc('\n', g_log);
            fflush(g_log);
        }
    }

    log_arg("arg1", a1);
    log_arg("arg2", a2);
    log_arg("arg3", a3);
    log_arg("arg4", a4);
    log_arg("arg5", a5);
    log_arg("arg6", a6);
    log_arg("arg7", a7);
    log_arg("arg8", a8);

    return (void *)1;
}

__declspec(dllexport) void __cdecl Unload(void)
{
    log_printf("Unload");
}
