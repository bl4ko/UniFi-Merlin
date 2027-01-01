#!/bin/sh
set -eu
test -f /.dockerenv
root=/guard
test -x "$root/bin/mock"
cd "$root"
mv bin/mock bin/base
for app in readlink awk sed; do ln -s busybox "bin/$app"; done
for app in mesh-radio openssl arping ebtables iptables flock; do ln -s mock "bin/$app"; done
ln -s /bin/mesh-radio tmp/merlin-mesh/mesh-radio
cp /src/mesh/parents.sh tmp/merlin-mesh/
mkdir -p proc/124
ln -s /usr/sbin/nas proc/124/exe
for i in 0 1 2 3 4; do mkdir -p "sys/class/net/eth$i"; echo 0 >"sys/class/net/eth$i/carrier"; done
cat >bin/mock <<'DRIVER'
#!/bin/sh
set -eu
fault=$(cat fault)
case "${0##*/}" in
    pidof) if test "$1" = nas; then echo 124; else cat monitor.pid; fi; exit 0;;
    dhdmode)
        if test "$1" = wl; then
            case "$4" in
                bssid) cat connected; exit 0;;
                sta_info)
                    if { test "$fault" = automatic || test "$fault" = cooldown; } &&
                        { test -f changed || test "$(cat peer)" = 02:00:00:00:00:01; }; then
                        echo 'state: AUTHENTICATED ASSOCIATED AUTHORIZED'
                        exit 0
                    fi;;
                chanspecs) echo '36 (0xd024)'; if test "$fault" != prohibited; then echo '44 (0xd02c)'; fi; exit 0;;
                channel) if test "$fault" = wrong-channel; then echo 'current mac channel 36'; else echo 'current mac channel 44'; fi; exit 0;;
                rssi) if test "$fault" = weak; then echo -85; else echo -62; fi; exit 0;;
                reassoc)
                    test "$5 $6 $7" = '02:00:00:00:00:02 -c 44'
                    echo "$5" >connected
                    echo reassoc >>operations
                    exit 0;;
            esac
        fi;;
    mesh-radio)
        echo "$1" >>operations
        case "$1" in
            join)
                test "$2 $3" = '02:00:00:00:00:02 44'
                read -r name
                test "$name" = vwire-0123456789abcdef
                echo "$2" >connected;;
            four) test "$fault" != four;;
            three) :;;
            arp) test "$fault" != arp;;
            *) exit 1;;
        esac
        exit 0;;
    nvram) test "$*" = 'get wl1_ssid'; echo vwire-0123456789abcdef; exit 0;;
    openssl) echo 0011223344; exit 0;;
    ebtables) echo '-i eth6 -j DROP'; if test "$fault" != filter; then echo '-o eth6 -j DROP'; fi; exit 0;;
    iptables|arping) exit 0;;
    flock) test "$fault" != busy; exit 0;;
    brctl)
        case "$1:$3" in
            delif:umesh-data) rm -rf /sys/class/net/br0/brif/umesh-data; exit 0;;
            addif:umesh-data)
                mkdir -p /sys/class/net/br0/brif/umesh-data
                mkdir -p /sys/class/net/umesh-data/brport
                echo 3 >/sys/class/net/umesh-data/brport/state
                if test "$fault" = wrong-parent-report; then
                    echo '145 false 02:00:00:00:00:01' >inform
                elif test "$fault" != no-inform; then
                    echo '145 false 02:00:00:00:00:02' >inform
                fi
                exit 0;;
        esac;;
    ip)
        case "$1:$2" in
            link:add)
                test "$3 $4 $5 $7 $8 $9 ${10}" = 'link eth6 name type vlan id 7'
                mkdir -p "/sys/class/net/$6/lower_eth6" "/proc/sys/net/ipv4/conf/$6" "/proc/sys/net/ipv6/conf/$6";;
            link:delete) rm -rf "/sys/class/net/$3";;
            -4:-o) echo '1: br0 inet 192.0.2.2/24';;
        esac
        exit 0;;
    sleep)
        if test "$PPID" = "$(cat supervisor.pid)"; then
            if test "$fault" = supervisor && test "$1" = 10; then
                kill -KILL "$PPID"
                exit 0
            fi
            t=$(cat /proc/uptime)
            test "$t" -lt 400
            echo "$((t+$1))" >/proc/clock
            mv /proc/clock /proc/uptime
            if test -f changed && test "$fault" != cooldown; then
                if test "$fault" != no-inform || test "$t" -gt 250; then touch stop; fi
            fi
            if test "$fault" = offline && test "$t" -gt 250; then touch kept stop; fi
            case "$fault:$1" in
                busy:10|filter:10|prohibited:10) test ! -f changing; touch kept stop;;
            esac
            /bin/busybox usleep 20000
        fi
        exit 0;;
esac
. /bin/base
DRIVER
chmod 700 bin/mock
/bin/sleep 120 &
monitor=$!
trap 'kill -CONT "$monitor"; kill -TERM "$monitor"' EXIT
mkdir -p "proc/$monitor"
echo psta_monitor >"proc/$monitor/comm"
cd tmp/merlin-mesh
echo "$monitor" >monitor.pid
echo 192.0.2.2 >address
echo '02:00:00:00:00:01 36 02:00:00:00:00:02 44' >parents
for case_name in manual automatic lost offline wrong-channel prohibited weak four arp busy filter wrong-parent-report no-inform cooldown supervisor; do
    kill -STOP "$monitor"
    echo "State: T" >"$root/proc/$monitor/status"
    rm -f lease-stalled retried service restored host-restored down change changed changing stop operations trial.log kept retry
    rm -rf recovering "$root/sys/class/net/br0/brif/eth6" "$root/sys/class/net/umesh-test"
    mkdir -p "$root/sys/class/net/br0/brif/umesh-data" "$root/sys/class/net/umesh-data/lower_eth6" "$root/sys/class/net/umesh-data/brport"
    echo 3 >"$root/sys/class/net/umesh-data/brport/state"
    echo 8 >"$root/proc/sys/net/ipv4/conf/eth6/arp_ignore"
    echo 100 >"$root/proc/uptime"
    echo "$case_name" >fault
    echo boot >mode
    echo 02:00:00:00:00:01 >peer
    cp peer connected
    echo 36 >channel
    echo '100 true 02:00:00:00:00:01' >inform
    touch armed active candidate switching four "$root/jffs/merlin-unifi/mesh.enabled"
    case "$case_name" in
        lost|no-inform) echo 00:00:00:00:00:00 >connected;;
        busy) echo '1 true 02:00:00:00:00:01' >inform; touch change;;
        automatic|cooldown|supervisor|offline) :;;
        *) touch change;;
    esac
    PATH=/bin:/usr/sbin:/usr/bin chroot "$root" /bin/sh -c 'cd /tmp/merlin-mesh; echo $$ >timer.pid; exec /bin/sh mesh.sh timer'
    test -f restored
    grep -Eq '^State:[[:space:]]*[RSD]' "/proc/$monitor/status"
    test ! -f armed
    if test -f stop; then
        test ! -f "$root/jffs/merlin-unifi/mesh.enabled"
        test ! -f retry
    else
        test -f "$root/jffs/merlin-unifi/mesh.enabled"
        test -f retry
        case "$case_name" in
            cooldown) reason=both-parents-failed;;
            supervisor) reason=supervisor-exit;;
            *) reason=parent-change-failed;;
        esac
        grep -Eq "^[0-9]+ $reason$" "$root/jffs/merlin-unifi/mesh.last-recovery"
    fi
    case "$case_name" in
        manual|automatic|lost|cooldown|no-inform|wrong-parent-report)
            test -f changed
            test "$(cat peer)" = 02:00:00:00:00:02
            test "$(grep -c '^arp$' operations)" = 2
            test "$(grep -c '^four$' operations)" = 1
            case "$case_name" in
                lost|no-inform) grep -qx join operations;;
                *) grep -qx reassoc operations;;
            esac;;
        busy|filter|prohibited|offline) test -f kept; test ! -e changed; test "$(cat operations)" = three;;
        *) test ! -f changed;;
    esac
    echo "Parent test $case_name passed"
done
