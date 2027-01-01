#!/bin/sh
set -eu
umask 077
ulimit -c 0
install=/jffs/merlin-unifi
work=/tmp/merlin-mesh
stamp(){ cut -d. -f1 /proc/uptime; }
wl(){ ./dhdmode wl -i eth6 "$@"; }
authorized(){ wl sta_info "$1" | grep -q 'AUTHENTICATED ASSOCIATED AUTHORIZED'; }

if test "${1:-}" = enroll || test "${1:-}" = boot; then
    test "$#" -eq 5 || test "$#" -eq 7
    cd "$install"
    exec 9>&-
    exec 8>/tmp/merlin-unifi-radio.lock
    flock -n 8
    test ! -f psta.enabled
    test ! -f /tmp/psta-trial/armed
    test ! -f /tmp/psta-trial/active
    if test "$1" = boot; then test -f mesh.enabled; else test ! -e mesh.enabled; fi
    test "$(nvram get productid)" = RT-AC86U
    test "$(nvram get buildno)" = 386.14
    test "$(nvram get wl1_ifname)" = eth6
    test "$(nvram get wl0_ifname)" = eth5
    test "$(nvram get wlc_band)" = 1
    wl ver | grep -Fq '10.10.122.20 (r683106)'
    ./dhdmode version 2>&1 | grep -Fq '1.363.45.84015 (r676423)'
    for addr in "$2" "$4"; do
        echo "$addr" | grep -Eq '^([0-9a-f]{2}:){5}[0-9a-f]{2}$'
    done
    test "$2" != "$4"
    echo "$3" | grep -Eq '^[1-9][0-9]{0,3}$'
    test "$3" -le 4094
    echo "$5" | grep -Eq '^[1-9][0-9]{1,2}$'
    wl channel | grep -Eq "^current mac channel[[:space:]]+$5$"
    test "$(wl bssid | tr A-F a-f)" = "$4"
    test "$(wl dwds)" = 1
    test "$(wl wsec)" = 4
    wl wpa_auth | grep -q WPA2-PSK
    test "$(wl wet_enab)" = 1
    test "$(wl psta)" = 0
    test "$(./dhdmode status)" = 'wet=1 psta=0'
    test -d /sys/class/net/br0/brif/eth6
    test "$(cat /proc/sys/net/ipv6/conf/eth6/disable_ipv6)" = 1
    raw_address=$(ip -4 addr show dev eth6)
    test -z "$raw_address"
    test ! -e /sys/class/net/umesh-test
    test ! -e /sys/class/net/umesh-data
    for nic in eth0 eth1 eth2 eth3 eth4; do test "$(cat "/sys/class/net/$nic/carrier")" = 0; done
    ./mesh-profile check
    authorized "$4"
    gw=$(nvram get lan_gateway)
    echo "$gw" | grep -Eq '^[0-9]+([.][0-9]+){3}$'
    ping -c1 -W1 "$gw" >/dev/null
    if test "$#" -eq 7; then
        echo "$6" | grep -Eq '^([0-9a-f]{2}:){5}[0-9a-f]{2}$'
        test "$6" != "$2"
        test "$6" != "$4"
        echo "$7" | grep -Eq '^[0-9]{2,3}$'
        wl chanspecs | grep -Eq "^$7[[:space:]]"
        test -f parents.sh
    fi
    mkdir "$work"
    trap 'rm -f "$work/mesh.profile"
        if test ! -f "$work/armed" && test -f "$install/mesh.enabled"; then touch "$work/retry"; fi' EXIT
    if test "$#" -eq 7; then
        cp parents.sh "$work/"
        echo "$2 $5 $6 $7" >"$work/parents"
    fi
    cp mesh.sh mesh-profile mesh-radio dhdmode "$work/"
    cd "$work"
    echo "$1" >mode
    echo "$2" >peer
    echo "$3" >vlan
    echo "$4" >original
    echo "$5" >channel
    echo "$5" >original-channel
    echo "$gw" >gateway
    nvram get lan_ipaddr >address
    grep -Eq '^[0-9]+([.][0-9]+){3}$' address
    cat /sys/class/net/br0/address >bridge-mac
    cat /proc/sys/net/ipv4/conf/eth6/arp_ignore >arp-ignore
    pidof psta_monitor >monitor.pid
    test "$(cat "/proc/$(cat monitor.pid)/comm")" = psta_monitor
    pidof nas >nas.pid
    test "$(readlink "/proc/$(cat nas.pid)/exe")" = /usr/sbin/nas
    cat >mesh.profile
    ./mesh-profile test <mesh.profile
    touch armed
    nohup sh mesh.sh timer 8>&- </dev/null >timer.log 2>&1 &
    echo "$!" >timer.pid
    for _ in 1 2 3 4 5; do test -e ready && break; usleep 200000; done
    test -e ready
    kill -0 "$(cat timer.pid)"
    nohup sh mesh.sh run </dev/null >trial.log 2>&1 &
    echo "$!" >trial.pid
    trap - EXIT
    exit 0
fi
cd "$work"
peer=$(cat peer)
gateway=$(cat gateway)
vlan=$(cat vlan)

isolated(){
    test ! -e /sys/class/net/eth6/master &&
    test ! -e /sys/class/net/eth6/brport &&
    test ! -e /sys/class/net/br0/brif/eth6 &&
    addr=$(ip -4 addr show dev eth6) && test -z "$addr" &&
    test -f armed && test ! -d recovering &&
    kill -0 "$(cat timer.pid)"
}

radio_ok(){
    test "$(wl bssid | tr A-F a-f)" = "$peer"
    status=$(wl sta_info "$peer")
    echo "$status" | grep -q 'AUTHENTICATED ASSOCIATED AUTHORIZED'
    echo "$status" | grep -wq DWDS_ACTIVE
    test "$(wl wet_enab)" = 0
    test "$(wl psta)" = 0
    test "$(./dhdmode status)" = 'wet=0 psta=0'
    test "$(wl wsec)" = 4
}

bands_ok(){
    test "$(./dhdmode wl -i eth5 wsec)" = 68
    test "$(./dhdmode wl -i wl1.1 wsec)" = 4
    for nic in eth5 wl1.1; do
        test "$(./dhdmode wl -i "$nic" bss)" = up
        ./dhdmode wl -i "$nic" wpa_auth | grep -q WPA2-PSK
    done
}

bridge_ok(){
    isolated
    test "$(cat /sys/class/net/br0/address)" = "$(cat bridge-mac)"
    test -d /sys/class/net/br0/brif/umesh-data
    test -e /sys/class/net/umesh-data/lower_eth6
    grep -Eq "VID:[[:space:]]+$vlan([[:space:]]|$)" /proc/net/vlan/umesh-data
    test "$(cat /proc/sys/net/ipv4/conf/eth6/arp_ignore)" = 8
    test "$(cat /proc/sys/net/ipv6/conf/eth6/disable_ipv6)" = 1
    monitor=$(cat monitor.pid)
    test "$monitor" = "$(pidof psta_monitor)"
    if test -e parents; then
        grep -q '^State:[[:space:]]*T' "/proc/$monitor/status"
    else
        grep -q '^State:[[:space:]]*[RSD]' "/proc/$monitor/status"
    fi
}

link_ok(){
    bridge_ok
    test "$(cat /sys/class/net/umesh-data/brport/state)" = 3
    radio_ok
    ./mesh-profile active
    bands_ok
}

health(){
    link_ok
    ping -c1 -W1 "$gateway" >/dev/null
}

wet_restored(){
    test "$(wl wet_enab)" = 1 && test "$(wl psta)" = 0 &&
    test "$(./dhdmode status)" = 'wet=1 psta=0' &&
    test -d /sys/class/net/br0/brif/eth6
}

retry_lease(){
    wet_restored || return 1
    test "$(nvram get lan_proto)" = dhcp || return 1
    test "$(nvram get lan_gateway)" = 0.0.0.0 || return 1
    test "$(nvram get wlc_state)" = 2 || return 1
    ./mesh-profile check || return 1
    original=$(cat original) || return 1
    home=$(cat original-channel) || return 1
    echo "$original" | grep -Eq '^([0-9a-f]{2}:){5}[0-9a-f]{2}$' || return 1
    echo "$home" | grep -Eq '^[0-9]{2,3}$' || return 1
    wl chanspecs | grep -Eq "^${home}[[:space:]]" || return 1
    wl reassoc "$original" -c "$home"
}

record_recovery(){
    logger -t merlin-mesh "Returning to ordinary wireless service: $1"
    if ! { echo "$(stamp) $1" >"$install/.mesh-recovery" &&
        mv "$install/.mesh-recovery" "$install/mesh.last-recovery"; }; then
        logger -t merlin-mesh "Could not save mesh recovery reason"
    fi
}

restore(){
    test -f armed || return 0
    mkdir recovering || return 0
    set +e
    if test -f stop; then
        if ! rm -f "$install/mesh.enabled"; then
            logger -t merlin-mesh "Could not disable automatic mesh startup"
        fi
        set -- operator-stop
    fi
    record_recovery "${1:-guard-exit}"
    if test ! -f switching; then
        rm -f mesh.profile armed
        if test -f "$install/mesh.enabled"; then touch retry; fi
        return 0
    fi
    rm -f active
    for nic in umesh-test umesh-data; do
        if test -e "/sys/class/net/$nic"; then ip link delete "$nic"; fi
    done
    if test -e four && test ! -e /sys/class/net/eth6/master; then ./mesh-radio three "$(cat peer)"; fi
    wl disassoc
    wl down
    if ! ./mesh-profile check; then ./mesh-profile restore; fi
    if ! ./mesh-profile check; then
        echo 'Profile rollback needs attention'
        rmdir recovering
        return 1
    fi
    rm -f mesh.profile
    wl psta 0
    wl wet_enab 1
    ./dhdmode restore
    if test "$(wl isup)" = 0 && test ! -e /sys/class/net/eth6/master; then
        brctl addif br0 eth6
    fi
    if test -f input; then iptables -t raw -D PREROUTING -i eth6 -j DROP; fi
    if test -f from; then ebtables -D FORWARD -i eth6 -j DROP; fi
    if test -f to; then ebtables -D FORWARD -o eth6 -j DROP; fi
    cat arp-ignore >/proc/sys/net/ipv4/conf/eth6/arp_ignore
    monitor=$(cat monitor.pid)
    if test -r "/proc/$monitor/comm" && test "$(cat "/proc/$monitor/comm")" = psta_monitor; then
        kill -CONT "$monitor"
    fi
    if ! service restart_wireless; then
        echo 'Wireless restart command failed'
        rmdir recovering
        return 1
    fi
    rm -f armed
    logger -t merlin-mesh "Original wireless service requested"
    set -e
    n=0
    while test "$n" -lt 30; do
        if wet_restored && ping -c1 -W1 "$gateway" >/dev/null 2>&1; then
            touch restored
            break
        fi
        if test "$n" = 10 && retry_lease; then
            echo "$(stamp) retrying DHCP on the original ordinary parent"
        fi
        n=$((n+1))
        sleep 2
    done
    if test -f "$install/mesh.enabled" && test ! -f stop; then touch retry; fi
    if test -f restored; then return 0; fi
    logger -t merlin-mesh "Wireless recovery not confirmed"
    return 1
}

new_vlan(){
    ip link add link eth6 name "$1" type vlan id "$vlan"
    echo 1 >"/proc/sys/net/ipv6/conf/$1/disable_ipv6"
    echo 8 >"/proc/sys/net/ipv4/conf/$1/arp_ignore"
    echo 2 >"/proc/sys/net/ipv4/conf/$1/arp_announce"
    test ! -e "/sys/class/net/$1/master"
    vlan_address=$(ip -4 addr show dev "$1")
    test -z "$vlan_address"
}

probe(){
    new_vlan umesh-test
    id=$(openssl rand -hex 5)
    test "${#id}" = 10
    mac=$(echo "$id" | sed 's/../:&/g')
    ip link set dev umesh-test address "02$mac"
    ip link set dev umesh-test up
    isolated
    ./mesh-radio arp "02$mac" "$gateway"
    ip link delete umesh-test
}

switch_link(){
    test -f armed
    test -f ready
    kill -0 "$(cat timer.pid)"
    trap 'restore startup-failed' EXIT
    trap 'exit 1' INT TERM
    touch switching
    kill -STOP "$(cat monitor.pid)"
    brctl delif br0 eth6
    isolated
    echo 8 >/proc/sys/net/ipv4/conf/eth6/arp_ignore
    iptables -t raw -I PREROUTING -i eth6 -j DROP
    touch input
    ebtables -I FORWARD 1 -i eth6 -j DROP
    touch from
    ebtables -I FORWARD 1 -o eth6 -j DROP
    touch to
    wl disassoc
    wl down
    isolated
    wl wet_enab 0
    ./dhdmode bridge
    test "$(wl wet_enab)" = 0
    test "$(wl psta)" = 0
    test "$(wl wsec)" = 4
    test "$(readlink "/proc/$(cat nas.pid)/exe")" = /usr/sbin/nas
    kill -TERM "$(cat nas.pid)"
    for _ in 1 2 3 4 5; do test ! -d "/proc/$(cat nas.pid)" && break; usleep 200000; done
    test ! -d "/proc/$(cat nas.pid)"
    isolated
    ./mesh-profile use <mesh.profile
    wl up
    isolated
    if ! pidof nas >/dev/null; then
        nohup /usr/sbin/nas 8>&- </dev/null >/dev/null 2>&1 &
    fi
    sleep 2
    pidof nas >/dev/null
    test "$(wl wsec)" = 4
    wl wpa_auth | grep -q 'WPA2-PSK'
    isolated
    ./mesh-radio join "$peer" "$(cat channel)" <mesh.profile
    wait_for_parent "$peer"
    touch four
    ./mesh-radio four "$peer"
    ./mesh-profile settle
    rm -f mesh.profile
    verify_path
    touch candidate
    trap - EXIT
    echo "$(stamp) tagged client bridge verified"
}

wait_for_parent(){
    for _ in 1 2 3 4 5 6 7 8 9 10 11 12 13 14 15; do
        sleep 1
        isolated
        test ! -e stop
        if test "$(wl bssid | tr A-F a-f)" = "$1" && authorized "$1"; then return 0; fi
    done
    return 1
}

verify_path(){
    sleep 1
    radio_ok
    echo "$(stamp) authenticated four-address uplink"
    probe
    probe
    isolated
    radio_ok
    new_vlan umesh-data
    ip link set dev umesh-data up
    isolated
    brctl addif br0 umesh-data
    for _ in 1 2 3 4 5; do
        test "$(cat /sys/class/net/umesh-data/brport/state)" = 3 && break
        sleep 1
    done
    test "$(cat /sys/class/net/umesh-data/brport/state)" = 3
    test "$(cat /sys/class/net/br0/address)" = "$(cat bridge-mac)"
    ip -4 -o addr show dev br0 | awk '{print $4}' | cut -d/ -f1 | grep -Fxq "$(cat address)"
    echo "$(stamp) forwarding on original bridge address"
    # The gateway may still map the lease to the old WET station.
    if ! arping -f -q -c 3 -w 4 -s "$(cat address)" -I br0 "$gateway"; then
        echo 'Gateway ARP not confirmed'
        exit 1
    fi
    echo "$(stamp) gateway MAC refreshed"
    for _ in 1 2 3 4 5; do
        if ping -c1 -W1 "$gateway" >/dev/null; then break; fi
        sleep 1
    done
    ping -c1 -W1 "$gateway" >/dev/null
    echo "$(stamp) gateway reachable over tagged bridge"
    # The stock monitor removes the LAN address on the first missed association.
    if test ! -f parents; then kill -CONT "$(cat monitor.pid)"; fi
    for _ in 1 2 3 4 5; do
        if sh mesh.sh health; then break; fi
        sleep 1
    done
    sh mesh.sh health
}

recent_inform(){
    test -s inform || return 1
    read -r last traffic source <inform || return 1
    if test -e parents && test "$source" != "$peer"; then return 1; fi
    case "$last" in ''|*[!0-9]*) return 1 ;; esac
    age=$(($(stamp)-last))
    test "$age" -ge 0 && test "$age" -le 90
}

stop_worker(){
    if test -f trial.pid && test ! -d recovering; then
        worker=$(cat trial.pid)
        if test -r "/proc/$worker/comm" && test "$(cat "/proc/$worker/comm")" = sh &&
            test "$(readlink "/proc/$worker/cwd")" = "$work"; then
            kill -TERM "$worker"
        fi
    fi
}

supervise(){
    deadline=$(($(stamp)+80))
    touch ready
    while test -e armed && test ! -f candidate; do
        if test "$(stamp)" -ge "$deadline" || test -f stop; then
            stop_worker
            restore startup-timeout
            return
        fi
        sleep 1
    done
    test -f candidate && test -f armed || return 0
    mode=$(cat mode)
    deadline=$(($(stamp)+900))
    good=0
    failures=0
    changed=0
    while test -e armed; do
        if ! kill -0 "$(cat timer.pid)" 2>/dev/null; then
            restore timer-lost
            return
        fi
        if test -f stop || { test "$mode" = boot && test ! -f "$install/mesh.enabled"; }; then
            restore operator-stop
            return
        fi
        if test ! -f active && test "$(stamp)" -ge "$deadline"; then
            restore approval-timeout
            return
        fi
        if test -e /sys/class/net/eth6/master || test ! -d /sys/class/net/br0/brif/umesh-data; then
            restore bridge-lost
            return
        fi
        if test -f active; then check="link"; else check="health"; fi
        if sh mesh.sh "$check"; then
            failures=0
            good=$((good+1))
        else
            good=0
            failures=$((failures+1))
        fi
        if test "$failures" -ge 3 || { test -f change && test -f parents && test -f active; }; then
            if test ! -f parents || test ! -f active; then
                restore link-failed
                return
            fi
            if test ! -f change && test "$changed" != 0 && test "$(stamp)" -lt "$((changed+300))"; then
                restore both-parents-failed
                return
            fi
            if ! watch_change; then
                restore parent-change-failed
                return
            fi
            good=0
            failures=0
        fi
        if test ! -f active && test "$good" -ge 3; then
            if test "$mode" = boot || { test "$mode" = enroll && test -f approved && recent_inform && test "$traffic" = true; }; then
                ./mesh-profile active
                if test "$mode" = enroll; then
                    touch "$install/mesh.enabled"
                    mode=boot
                fi
                touch active
                logger -t merlin-mesh "Four-address mesh uplink active"
            fi
        fi
        if test -f parents && test "$failures" -gt 0; then sleep 2; else sleep 10; fi
    done
}

if test -f parents; then
    . ./parents.sh
fi

case "${1:-}" in
    run) switch_link ;;
    change) test -f parents; change_parent ;;
    supervise)
        test -f parents
        test -e armed
        echo "$$" >supervisor.pid
        supervise
        ;;
    timer)
        trap 'restore timer-exit' EXIT
        trap 'exit 1' INT TERM
        if test -f parents; then
            sh mesh.sh supervise &
            supervisor=$!
            if ! wait "$supervisor"; then echo 'Mesh supervisor stopped unexpectedly'; fi
            if test -f armed; then
                stop_worker
                restore supervisor-exit
            fi
        else
            supervise
        fi
        trap - EXIT
        ;;
    link) link_ok ;;
    health) health ;;
    *) exit 2 ;;
esac
