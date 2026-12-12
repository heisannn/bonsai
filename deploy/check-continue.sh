#!/bin/sh
# Run on the OrbStack host. The probe omits score fields so no play is saved.
set -eu
for scheme in http https; do
    base="$scheme://osu.bonsai-dev.orb.local"
    headers=$(head -c 25000 /dev/zero | /usr/bin/curl --http1.1 -sS --max-time 10 \
        -H 'Expect: 100-continue' -F 'probe=@-' -D - -o /dev/null \
        "$base/web/osu-submit-modular-selector.php" \
        --next --http1.1 -sS --max-time 10 -D - -o /dev/null "$base/healthz")
    codes=$(printf '%s\n' "$headers" | awk '/^HTTP\// {print $2}' | paste -sd ' ' -)
    echo "$scheme: $codes"
    test "$codes" = '100 200 200'
done
