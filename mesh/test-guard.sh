#!/bin/sh
set -eu
test -f /.dockerenv
root=/guard
mkdir -p "$root/bin" "$root/lib" "$root/tmp/merlin-mesh" "$root/jffs/merlin-unifi" "$root/dev"
cp /bin/busybox "$root/bin/"
cp /lib/ld-musl-*.so.1 "$root/lib/"
touch "$root/dev/null"
for name in sh grep cat mkdir touch rm cut tr mv; do ln -s busybox "$root/bin/$name"; done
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
        if test -f outage && test ! -f survived; then
            test -f /jffs/merlin-unifi/mesh.enabled
            test ! -f service
            count=$(cat outage)
            echo "$((count+1))" >outage
            echo 86400 >/proc/uptime
            if test "$count" = 5; then
                echo '86400 true' >inform
                rm -f gateway-offline
                touch survived
            fi
        else
            touch stop
        fi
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
 ping)
    if test -f gateway-offline && test -f active; then exit 1; fi
    if test -f late-gateway; then exit 1; fi
    if test -f lease-stalled && test ! -f retried; then exit 1; fi;;
 logger) :;;
 *) exit 3;;
esac
DRIVER
chmod +x "$root/bin/mock"
for name in mesh-profile dhdmode ip pidof service sleep brctl logger ping nvram; do ln -s mock "$root/bin/$name"; done
cd "$root"
mkdir -p proc/123 sys/class/net/br0/brif/umesh-data sys/class/net/umesh-data/lower_eth6 proc/net/vlan proc/sys/net/ipv4/conf/eth6 proc/sys/net/ipv6/conf/eth6
echo 'State: S' >proc/123/status
mkdir -p sys/class/net/umesh-data/brport
echo 3 >sys/class/net/umesh-data/brport/state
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
for mode in approve boot disabled offline gateway no-data stale wrong-vlan timeout late-gateway lease; do
    rm -f service restored host-restored down deleted approved active ready saw-active stop inform candidate lease-stalled retried outage survived gateway-offline late-gateway retry "$root/jffs/merlin-unifi/mesh.enabled"
    rm -rf recovering "$root/sys/class/net/br0/brif/eth6"
    echo 100 >"$root/proc/uptime"
    echo 'VID: 7 REORDER_HDR: 1' >"$root/proc/net/vlan/umesh-data"
    echo 8 >"$root/proc/sys/net/ipv4/conf/eth6/arp_ignore"
    echo enroll >mode
    touch armed switching candidate
    case "$mode" in
        approve) touch approved; echo '100 true' >inform;;
        boot) echo boot >mode; touch "$root/jffs/merlin-unifi/mesh.enabled";;
        disabled) echo boot >mode; touch approved; echo '100 true' >inform;;
        offline|gateway)
            touch approved
            echo '100 true' >inform
            echo 0 >outage
            if test "$mode" = gateway; then touch gateway-offline; fi;;
        no-data) touch approved; echo '100 false' >inform;;
        stale) touch approved; echo '1 true' >inform;;
        wrong-vlan) touch approved; echo '100 true' >inform; echo 'VID: 8' >"$root/proc/net/vlan/umesh-data";;
        timeout) rm candidate;;
        lease) touch lease-stalled stop;;
        late-gateway) echo boot >mode; touch "$root/jffs/merlin-unifi/mesh.enabled" late-gateway;;
    esac
    result=0
    PATH=/bin:/usr/sbin:/usr/bin chroot "$root" /bin/sh /tmp/merlin-mesh/mesh.sh timer || result=$?
    case "$mode" in
        approve|boot) test -f saw-active;;
        offline|gateway) test -f saw-active; test -f survived;;
        *) test ! -f saw-active;;
    esac
    case "$mode" in
        lease|late-gateway) test "$(cat retried)" = retry;;
        *) test ! -f retried;;
    esac
    test -f service
    test -f host-restored
    test ! -f armed
    if test "$mode" = late-gateway; then
        test "$result" = 1
        test ! -f restored
        test -f retry
        test -f "$root/jffs/merlin-unifi/mesh.enabled"
    else
        test "$result" = 0
        test -f restored
        test ! -f retry
        test ! -f "$root/jffs/merlin-unifi/mesh.enabled"
    fi
    case "$mode" in
        stale|no-data) reason=approval-timeout;;
        wrong-vlan|late-gateway) reason=link-failed;;
        timeout) reason=startup-timeout;;
        *) reason=operator-stop;;
    esac
    grep -Eq "^[0-9]+ $reason$" "$root/jffs/merlin-unifi/mesh.last-recovery"
    grep -qx umesh-data deleted
    echo "$mode passed"
done
sh /src/mesh/test-parents.sh
