#!/bin/sh
set -eu
umask 077
install_dir=/jffs/merlin-unifi

gateway_ok() {
    gateway=$(nvram get lan_gateway)
    case "$gateway" in
        ''|0.0.0.0|*[!0-9.]*) return 1 ;;
    esac
    ping -c "$1" -W 1 "$gateway" >/dev/null
}

compatible() {
    test "$(nvram get productid)" = RT-AC86U &&
    test "$(nvram get buildno)" = 386.14 &&
    wl -i eth6 ver | grep -Fq '10.10.122.20 (r683106)' &&
    dhd -i eth6 version 2>&1 | grep -Fq '1.363.45.84015 (r676423)'
}

if test "${1:-}" = check; then
    compatible
    gateway_ok 1
    exec ./dhdmode status
fi

if test "${1:-}" = boot; then
    test -f "$install_dir/psta.enabled" || exit 0
    test ! -e /tmp/psta-trial || exit 0
    mkdir /tmp/psta-trial
    cd /tmp/psta-trial
    cp "$install_dir/dhdmode" "$install_dir/trial.sh" .
    attempt=0
    while test "$attempt" -lt 36; do
        attempt=$((attempt+1))
        if compatible &&
            test "$(wl -i eth6 wet_enab)" = 1 &&
            test "$(wl -i wl1.1 bss)" = up &&
            pidof psta_monitor >/dev/null &&
            gateway_ok 1; then
            exec sh trial.sh startup
        fi
        sleep 5
    done
    logger -t merlin-psta "Uplink unavailable at startup, leaving Merlin in control"
    exit 1
fi
cd /tmp/psta-trial

snapshot() {
    for k in wlc_band wlc_ssid wlc_psta sw_mode wl0_ssid wl1.1_ssid wl0_auth_mode_x wl1.1_auth_mode_x wl0_crypto wl1.1_crypto wl1_mode wl1.1_bss_enabled wl0_bss_enabled wl1_chanspec wl0_chanspec wl1_wpa_psk wl0_wpa_psk wl1.1_wpa_psk wlc_wpa_psk; do
        nvram get "$k"
    done | openssl dgst -sha256
}

resume() {
    monitor=$(cat monitor.pid)
    if test -f "/proc/$monitor/comm" && test "$(cat "/proc/$monitor/comm")" = psta_monitor; then
        kill -CONT "$monitor"
    fi
}

restore() {
    test -f armed || return 0
    test ! -d restoring || return 0
    mkdir restoring || return 0
    set +e
    resume
    if test -f managed && test -f "$install_dir/psta.enabled"; then
        rm "$install_dir/psta.enabled"
    fi
    logger -t merlin-psta "Restoring WET and normal wireless service"
    wl -i eth6 down
    wl -i eth6 psta 0
    wl -i eth6 wet_enab 1
    ./dhdmode restore
    wl -i eth6 up
    service restart_wireless
    echo "Wireless restore requested"
}

check_bands() {
    for nic in eth5 wl1.1; do
        test "$(wl -i "$nic" bss)" = up
        wl -i "$nic" wpa_auth | grep -q WPA2-PSK
        test "$(wl -i "$nic" wsec)" = "$(cat "$nic.wsec")"
    done
    current=$(wl -i eth6 bssid)
    if test ! -f active; then test "$current" = "$(cat parent)"; fi
    wl -i eth6 sta_info "$current" | grep -q 'AUTHENTICATED ASSOCIATED AUTHORIZED'
}

health() {
    check_bands
    test "$(wl -i eth6 psta)" = 1
    test "$(wl -i eth6 wet_enab)" = 0
    test "$(./dhdmode status)" = 'wet=0 psta=1'
    monitor=$(pidof psta_monitor)
    grep -q '^State:[[:space:]]*[RSD]' "/proc/$monitor/status"
    gateway_ok 2
}

observe() {
    echo "Sample $(cut -d. -f1 /proc/uptime)"
    for nic in eth5 wl1.1; do
        stations=$(wl -i "$nic" autho_sta_list)
        for mac in $stations; do
            echo "Client $nic $mac"
            if ! wl -i "$nic" sta_info "$mac" | grep -E 'in network|state:|total bytes|data bytes'; then continue; fi
            for path in /sys/class/net/wl1.*; do
                proxy=${path##*/}
                test "$proxy" != wl1.1 || continue
                test "$(cat "$path/address")" = "$(echo "$mac" | tr A-F a-f)" || continue
                if test "$(wl -i "$proxy" bssid)" = "$(cat parent)" &&
                    wl -i "$proxy" autho_sta_list | grep -iqx "$(cat parent)"; then
                    echo "Authorized proxy $proxy for $mac"
                    touch proxy-seen
                fi
            done
        done
    done
}

case "${1:-}" in
    start|enroll|startup)
        if test "$1" = startup; then test -f "$install_dir/psta.enabled"; fi
        if test "$1" != start; then touch managed; fi
        test ! -e armed
        test ! -e ready
        test ! -d restoring
        compatible
        test "$(nvram get wlc_band)" = 1
        test "$(nvram get wl1_ifname)" = eth6
        test "$(nvram get wl1_mode)" = wet
        gateway_ok 2
        test "$(wl -i eth6 psta)" = 0
        test "$(wl -i eth6 wet_enab)" = 1
        test "$(./dhdmode status)" = 'wet=1 psta=0'
        wl -i eth6 bssid >parent
        wl -i eth5 wsec >eth5.wsec
        wl -i wl1.1 wsec >wl1.1.wsec
        test "$(cat eth5.wsec)" = 68
        test "$(cat wl1.1.wsec)" = 4
        check_bands
        pidof psta_monitor >monitor.pid
        test "$(cat "/proc/$(cat monitor.pid)/comm")" = psta_monitor
        snapshot >before
        touch armed
        nohup sh trial.sh timer "$1" </dev/null >timer.log 2>&1 &
        echo $! >timer.pid
        for _ in 1 2 3; do test -e ready && break; sleep 1; done
        test -f ready
        kill -0 "$(cat timer.pid)"
        nohup sh trial.sh run "$1" </dev/null >trial.log 2>&1 &
        echo $! >trial.pid
        ;;
    timer)
        touch ready
        case "$2" in
            start) limit=290 ;;
            enroll) limit=600 ;;
            startup) limit=90 ;;
            *) exit 2 ;;
        esac
        end=$(($(cut -d. -f1 /proc/uptime) + limit))
        while test -f armed && test ! -d restoring; do
            if test "$(cut -d. -f1 /proc/uptime)" -ge "$end"; then
                restore
                exit 1
            fi
            sleep 5
        done
        test -f active || exit 0
        failures=0
        while test ! -d restoring; do
            sleep 30
            if sh trial.sh health; then
                failures=0
            else
                failures=$((failures+1))
                if test "$failures" -ge 3; then
                    touch armed
                    restore
                    exit 1
                fi
            fi
        done
        ;;
    run)
        test -f armed
        test -f ready
        kill -0 "$(cat timer.pid)"
        trap restore EXIT
        kill -STOP "$(cat monitor.pid)"
        wl -i eth6 down
        wl -i eth6 wet_enab 0
        wl -i eth6 psta 1
        ./dhdmode trial
        wl -i eth6 up
        wl -i eth6 join "$(nvram get wlc_ssid)" imode bss amode wpa2psk -b "$(cat parent)"
        sleep 10
        resume
        case "$2" in
            start) duration=245 ;;
            enroll) duration=550 ;;
            startup) duration=50 ;;
            *) exit 2 ;;
        esac
        end=$(($(cut -d. -f1 /proc/uptime) + duration))
        good=0
        while test "$(cut -d. -f1 /proc/uptime)" -lt "$end" && test ! -e stop; do
            health
            observe
            good=$((good+1))
            if test "$good" -ge 3 && { test "$2" = startup || { test "$2" = enroll && test -f approved && test -f proxy-seen; }; }; then
                snapshot >after
                cmp before after
                test ! -d restoring
                kill -0 "$(cat timer.pid)"
                touch "$install_dir/psta.enabled"
                touch active
                rm armed
                trap - EXIT
                logger -t merlin-psta "Direct proxy stations active"
                exit 0
            fi
            sleep 10
        done
        ;;
    health) health ;;
    disable)
        test -f active
        touch armed
        restore
        ;;
    verify)
        test -d restoring
        snapshot >after
        cmp before after
        test "$(./dhdmode status)" = 'wet=1 psta=0'
        test "$(wl -i eth6 psta)" = 0
        test "$(wl -i eth6 wet_enab)" = 1
        check_bands
        pidof psta_monitor
        gateway_ok 3
        ;;
    *) exit 2 ;;
esac
