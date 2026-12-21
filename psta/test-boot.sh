#!/bin/sh
set -eu
test -f /.dockerenv
mkdir -p /jffs/merlin-unifi /mock
cp /src/psta/trial.sh /jffs/merlin-unifi/
cp /src/services-start /jffs/merlin-unifi/
cd /jffs/merlin-unifi
export PATH="/mock:$PATH"
echo 192.0.2.1 >controller
echo dummy >pairing.json
echo 0 > /mock/mode
echo 0 > /mock/host
cat > /mock/driver <<'DRV'
#!/bin/sh
set -eu
case "${0##*/}" in
 nvram)
 case "$2" in
 productid) echo RT-AC86U;;
 buildno) echo 386.14;;
 wlc_band) echo 1;;
 wl1_ifname) echo eth6;;
 wl1_mode) echo wet;;
 lan_gateway) echo 192.0.2.1;;
 wlc_ssid) echo mock;;
 esac;;
 dhd) echo "1.363.45.84015 (r676423)";;
 openssl) sha256sum;;
 ping) test ! -f /mock/loss;;
 logger) echo "$*" >> /mock/events;;
 agent) echo agent >> /mock/events; exec /bin/sleep 120;;
 service) test "$1" = restart_wireless; touch /mock/restored;;
 dhdmode)
 case "$1" in
 wl) shift; exec /mock/wl "$@";;
 version) exec /mock/dhd -i eth6 version;;
 trial) echo 1 >/mock/host;;
 restore) echo 0 >/mock/host;;
 status) v=$(cat /mock/host); echo "wet=$((1-v)) psta=$v";;
 esac;;
 sleep) /bin/sleep 0.15;;
 wl)
 case "$3" in
 ver) echo "10.10.122.20 (r683106)";;
 wet_enab) echo "$((1-$(cat /mock/mode)))";;
 psta) if test "$#" -gt 3; then echo "$4" >/mock/mode; else cat /mock/mode; fi;;
 bss) echo up;;
 bssid) echo 02:00:00:00:00:01;;
 wsec) if test "$2" = eth5; then echo 68; else echo 4; fi;;
 wpa_auth) echo WPA2-PSK;;
 sta_info) echo 'state: AUTHENTICATED ASSOCIATED AUTHORIZED'; echo 'rx ucast pkts: 9';;
 autho_sta_list)
    if test "$2" = wl1.1 && test -f /mock/client; then
        if test -f /mock/polls; then echo 02:00:00:00:00:33; else echo 02:00:00:00:00:22; fi
        echo sample >>/mock/polls
    fi;;
 down|up|join) :;;
 *) exit 2;;
 esac;;
esac
DRV
chmod 700 /mock/driver
for tool in nvram ping logger service sleep wl openssl dhd; do ln -s driver /mock/"$tool"; done
ln -s /mock/driver dhdmode
ln -s /mock/driver agent
cp /bin/busybox /mock/psta_monitor
/bin/sh -c 'exec -a sleep /mock/psta_monitor 120' &
monitor=$!
/bin/sleep 0.1
test "$(cat /proc/$monitor/comm)" = psta_monitor
sh services-start
test ! -e /tmp/psta-trial
touch psta.enabled
sh services-start
wait_for(){
 for _ in $(seq 1 80); do
    test ! -f "$1" || return 0
    /bin/sleep 0.1
 done
 cat /tmp/merlin-psta-boot.log /tmp/psta-trial/*.log /mock/events
 return 1
}
wait_for /tmp/psta-trial/active
test "$(cat /mock/host)" = 1
test "$(cat /mock/mode)" = 1
test "$(grep -c ^agent /mock/events)" = 1
sh trial.sh health
echo 'Startup, mode activation, health and duplicate start passed'
case "${FAULT:-gateway}" in
    gateway) touch /mock/loss ;;
    client) touch /mock/client ;;
    *) exit 2 ;;
esac
wait_for /mock/restored
test ! -e psta.enabled
test "$(cat /mock/host)" = 0
test "$(cat /mock/mode)" = 0
test "$(grep -c 'Restoring' /mock/events)" = 1
if test "${FAULT:-gateway}" = client; then
    test "$(wc -l </mock/polls)" -eq 4
    grep -q 'Client proxy authorization failed' /mock/events
fi
echo "Simulated ${FAULT:-gateway} failure restored both layers and disabled next start"
