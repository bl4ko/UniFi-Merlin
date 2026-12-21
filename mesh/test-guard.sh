#!/bin/sh
set -eu
test -f /.dockerenv
root=/guard
mkdir -p "$root/bin" "$root/lib" "$root/tmp/merlin-mesh" "$root/jffs/merlin-unifi" "$root/dev"
cp /bin/busybox "$root/bin/"
cp /lib/ld-musl-*.so.1 "$root/lib/"
touch "$root/dev/null"
for name in sh grep cat mkdir touch rm cut tr; do ln -s busybox "$root/bin/$name"; done
cp /src/mesh/mesh.sh "$root/tmp/merlin-mesh/"
cat >"$root/bin/mock" <<'DRIVER'
#!/bin/sh
set -eu
case "${0##*/}" in
 dhdmode)
    case "$1" in
      restore) touch host-restored;;
      status) if test -f host-restored; then echo 'wet=1 psta=0'; else echo 'wet=0 psta=0'; fi;;
      wl)
        case "$4" in
            bssid) cat peer;;
            chanspecs) echo '36 (0xd024)';;
            reassoc)
                test "$5 $6 $7" = '02:00:00:00:00:09 -c 36'
                test -f host-restored
                echo retry >>retried;;
            sta_info) echo 'state: AUTHENTICATED ASSOCIATED AUTHORIZED'; echo 'flags 0x1: DWDS_ACTIVE';;
            psta|isup) echo 0;;
            wet_enab) if test -f host-restored; then echo 1; else echo 0; fi;;
            wpa_auth) echo WPA2-PSK;;
            bss) echo up;;
            wsec) if test "$3" = eth5; then echo 68; else echo 4; fi;;
            down) touch down;;
            disassoc) :;;
            *) exit 2;;
        esac;;
    esac;;
 ip)
    if test "$1" = link; then echo "$3" >>deleted; fi;;
 pidof) echo 123;;
 mesh-profile) test "$1" = check || test "$1" = active;;
 service) test "$1" = restart_wireless; touch service;;
 sleep)
    if test -f active; then
        touch saw-active
        touch stop
    else
        step=$(cat /proc/uptime)
        test "$step" -lt 1100
        echo "$((step+10))" >/proc/uptime
    fi;;
 brctl) test "$3" = eth6; mkdir -p /sys/class/net/br0/brif/eth6;;
 nvram)
    case "$2" in
      lan_proto) echo dhcp;;
      lan_gateway) echo 0.0.0.0;;
      wlc_state) echo 2;;
      *) exit 2;;
    esac;;
 ping) if test -f lease-stalled && test ! -f retried; then exit 1; fi;;
 logger) :;;
 *) exit 3;;
esac
DRIVER
chmod +x "$root/bin/mock"
for name in mesh-profile dhdmode ip pidof service sleep brctl logger ping nvram; do ln -s mock "$root/bin/$name"; done
cd "$root"
mkdir -p proc/123 sys/class/net/br0/brif/umesh-data sys/class/net/umesh-data/lower_eth6 proc/net/vlan proc/sys/net/ipv4/conf/eth6 proc/sys/net/ipv6/conf/eth6
echo 'State: S' >proc/123/status
echo 'VID: 7 REORDER_HDR: 1' >proc/net/vlan/umesh-data
echo 8 >proc/sys/net/ipv4/conf/eth6/arp_ignore
echo 1 >proc/sys/net/ipv6/conf/eth6/disable_ipv6
echo 02:00:00:00:00:03 >sys/class/net/br0/address
cd tmp/merlin-mesh
ln -s /bin/dhdmode dhdmode
ln -s /bin/mesh-profile mesh-profile
echo 02:00:00:00:00:01 >peer
echo 02:00:00:00:00:03 >bridge-mac
echo 192.0.2.1 >gateway
echo 7 >vlan
echo 1 >timer.pid
echo 123 >monitor.pid
echo 0 >arp-ignore
echo 02:00:00:00:00:09 >original
echo 36 >original-channel
for mode in approve boot no-data stale wrong-vlan timeout lease; do
    rm -f service restored host-restored down deleted approved active ready saw-active stop inform candidate lease-stalled retried
    rm -rf recovering "$root/sys/class/net/br0/brif/eth6"
    echo 100 >"$root/proc/uptime"
    echo 'VID: 7 REORDER_HDR: 1' >"$root/proc/net/vlan/umesh-data"
    echo 8 >"$root/proc/sys/net/ipv4/conf/eth6/arp_ignore"
    echo enroll >mode
    touch armed switching candidate
    case "$mode" in
        approve) touch approved; echo '100 true' >inform;;
        boot) echo boot >mode; echo '100 false' >inform;;
        no-data) touch approved; echo '100 false' >inform;;
        stale) touch approved; echo '1 true' >inform;;
        wrong-vlan) touch approved; echo '100 true' >inform; echo 'VID: 8' >"$root/proc/net/vlan/umesh-data";;
        timeout) rm candidate;;
        lease) touch lease-stalled stop;;
    esac
    PATH=/bin:/usr/sbin:/usr/bin chroot "$root" /bin/sh /tmp/merlin-mesh/mesh.sh timer
    case "$mode" in
        approve|boot) test -f saw-active;;
        *) test ! -f saw-active;;
    esac
    if test "$mode" = lease; then test "$(cat retried)" = retry; else test ! -f retried; fi
    test -f service
    test -f host-restored
    test -f restored
    test ! -f armed
    test ! -f "$root/jffs/merlin-unifi/mesh.enabled"
    grep -qx umesh-data deleted
    echo "$mode passed"
done
sh /src/mesh/test-parents.sh
