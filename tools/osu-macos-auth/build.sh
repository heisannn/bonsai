#!/bin/sh
set -eu

cd "$(dirname "$0")"

CC=${CC:-i686-w64-mingw32-gcc}
WINDRES=${WINDRES:-i686-w64-mingw32-windres}

rm -f auth_stub.res auth_stub.dll

"$WINDRES" -O coff -i auth_stub.rc -o auth_stub.res
"$CC" -shared -Os -s \
    -o auth_stub.dll \
    auth_stub.c auth_stub.res auth_stub.def \
    -mcrtdll=msvcrt -lkernel32

echo "built: $(cd "$(dirname "$0")" && pwd)/auth_stub.dll"
file auth_stub.dll
md5 -q auth_stub.dll 2>/dev/null || md5sum auth_stub.dll
