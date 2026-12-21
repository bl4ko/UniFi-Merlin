#!/bin/sh
change_parent(){
    exec 8>/tmp/merlin-unifi-radio.lock
    flock -n 8
    test -f active
    test -f "${install:?}/mesh.enabled"
    test ! -f "$install/psta.enabled"
    test ! -f stop
    test ! -e /sys/class/net/umesh-test
    bridge_ok
    ./mesh-profile active
    bands_ok
    for nic in eth0 eth1 eth2 eth3 eth4; do test "$(cat "/sys/class/net/$nic/carrier")" = 0; done
    test "$(./dhdmode status)" = 'wet=0 psta=0'
    test "$(wl wet_enab)" = 0
    test "$(wl psta)" = 0
    iptables -t raw -C PREROUTING -i eth6 -j DROP
    ebtables -L FORWARD | grep -q '^-i eth6 -j DROP'
    ebtables -L FORWARD | grep -q '^-o eth6 -j DROP'
    read -r first first_ch second second_ch <parents
    case "$peer" in
        "$first") target=$second; next_ch=$second_ch;;
        "$second") target=$first; next_ch=$first_ch;;
        *) exit 1;;
    esac
    test "$target" != "$peer"
    echo "$target" | grep -Eq '^([0-9a-f]{2}:){5}[0-9a-f]{2}$'
    echo "$next_ch" | grep -Eq '^[0-9]{2,3}$'
    wl chanspecs | grep -Eq "^${next_ch}[[:space:]]"
    test "$(cat "/proc/$(cat monitor.pid)/comm")" = psta_monitor
    test "$(readlink "/proc/$(pidof nas)/exe")" = /usr/sbin/nas
    echo "$(stamp) validated standby channel $next_ch"
    touch changing
    brctl delif br0 umesh-data
    ip link delete umesh-data
    isolated
    current=$(wl bssid | tr A-F a-f)
    if test "$current" = "$peer" && authorized "$peer"; then
        ./mesh-radio three "$peer"
        wl reassoc "$target" -c "$next_ch"
    elif test "$current" != "$target" || ! authorized "$target"; then
        nvram get wl1_ssid | ./mesh-radio join "$target" "$next_ch"
    fi
    echo "$(stamp) waiting for the replacement parent"
    wait_for_parent "$target"
    wl channel | grep -Eq "^current mac channel[[:space:]]+$next_ch$"
    signal=$(wl rssi)
    test "$signal" -ge -78
    test "$signal" -lt 0
    echo "$(stamp) replacement authorized at $signal dBm"
    test ! -f stop
    ./mesh-radio four "$target"
    echo "$target" >next-peer
    mv next-peer peer
    peer=$target
    echo "$next_ch" >channel
    verify_path
    echo "$(stamp) replacement bridge ready"
}

watch_change(){
    started=$(stamp) || return 1
    rm -f change changing || return 1
    sh mesh.sh change </dev/null >>trial.log 2>&1 &
    worker=$!
    echo "$worker" >trial.pid
    while kill -0 "$worker" 2>/dev/null; do
        if test -f stop || test "$(stamp)" -ge "$((started+50))"; then
            stop_worker
            return 1
        fi
        sleep 1
    done
    if ! wait "$worker"; then
        if test ! -f changing && sh mesh.sh health && recent_inform; then
            logger -t merlin-mesh "Kept current parent after preflight failed"
            return 0
        fi
        return 1
    fi
    peer=$(cat peer) || return 1
    last=0
    while test "$(stamp)" -lt "$((started+90))" && test ! -e stop; do
        if recent_inform && test "$last" -gt "$started" && sh mesh.sh health; then
            changed=$(stamp)
            echo "$changed" >changed || return 1
            rm -f changing || return 1
            logger -t merlin-mesh "Verified replacement mesh parent"
            return 0
        fi
        sleep 2
    done
    return 1
}
