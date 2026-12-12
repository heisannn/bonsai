#!/bin/sh
# macOS launchd owns only the two loopback listeners; nc runs as nobody.
set -eu
PATH=/usr/bin:/bin:/usr/sbin:/sbin
[ "$(uname -s)" = Darwin ] && [ "$(id -u)" = 0 ] || {
    echo 'Run on macOS with sudo.' >&2
    exit 1
}
case ${1:-install} in install|remove) ;; *) exit 2 ;; esac
hosts='127.0.0.1 bonsai.test c.bonsai.test ce.bonsai.test c4.bonsai.test c5.bonsai.test c6.bonsai.test osu.bonsai.test a.bonsai.test b.bonsai.test assets.bonsai.test api.bonsai.test # bonsai-local'
tmp=$(mktemp /private/tmp/bonsai.XXXXXXXX)
trap 'rm -f "$tmp"' EXIT
for port in 80 443; do
    label=local.bonsai.proxy.$port
    file=/Library/LaunchDaemons/$label.plist
    if [ "${1:-}" = remove ]; then
        if [ -f "$file" ] && grep -q 'bonsai-local-forward' "$file"; then
            launchctl bootout "system/$label" 2>/dev/null || true
            rm "$file"
        fi
        continue
    fi
    case $port in
        80) target=8080 ;;
        443) target=8443 ;;
    esac
    cat > "$tmp" <<PLIST
<?xml version="1.0" encoding="UTF-8"?>
<!-- bonsai-local-forward -->
<plist version="1.0">
<dict>
  <key>Label</key><string>$label</string>
  <key>UserName</key><string>nobody</string>
  <key>ProgramArguments</key>
  <array><string>/usr/bin/nc</string><string>127.0.0.1</string><string>$target</string></array>
  <key>inetdCompatibility</key><dict><key>Wait</key><false/></dict>
  <key>Sockets</key><dict><key>Listeners</key><dict>
    <key>SockNodeName</key><string>127.0.0.1</string>
    <key>SockServiceName</key><string>$port</string>
    <key>SockFamily</key><string>IPv4</string>
  </dict></dict>
</dict>
</plist>
PLIST
    if [ -e "$file" ]; then
        cmp "$tmp" "$file"
    else
        install -o root -g wheel -m 644 "$tmp" "$file"
    fi
    launchctl print "system/$label" >/dev/null 2>&1 || launchctl bootstrap system "$file"
done
if [ "${1:-}" = remove ]; then
    sed -i '' '/ # bonsai-local$/d' /etc/hosts
elif ! grep -Fqx "$hosts" /etc/hosts; then
    printf '\n%s\n' "$hosts" >> /etc/hosts
fi
