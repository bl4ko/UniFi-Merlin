# Install and recover

## 1. Check the router

Use a private working directory on a trusted workstation. Build from a reviewed commit. The controller must be reachable from the router at its private IPv4 address on TCP 8080. This release expects a WPA2/AES repeater, eth5 for 2.4 GHz, eth6 for the 5 GHz parent, wl1.1 for 5 GHz clients, and br0 for management.

On the workstation, set ROUTER to your verified SSH alias. Check space on JFFS first. This example creates a new directory and stops if one already exists.

```sh
ssh "$ROUTER" 'df -h /jffs'
ssh "$ROUTER" 'umask 077; mkdir /jffs/merlin-unifi && cd /jffs/merlin-unifi && tar -xzf -' <build/UniFi-Merlin-arm64.tar.gz
cat build/SHA256SUMS
ssh "$ROUTER" 'cd /jffs/merlin-unifi && openssl dgst -sha256 agent dhdmode services-start trial.sh LICENSE NOTICE'
```

Compare all digests with the local build before executing anything. On the router, as the administrator:

```sh
cd /jffs/merlin-unifi
umask 077
chmod 700 agent dhdmode services-start
./agent -check
```

## 2. Pair in the foreground

Read [security](../SECURITY.md). Set CONTROLLER to the private IPv4 of your own UniFi Network instance.

```sh
printf '%s\n' "$CONTROLLER" > controller
./agent "$CONTROLLER" ./pairing.json
```

Adopt the AC HD matching `nvram get lan_hwaddr`. A 404 while waiting is normal. Confirm advancing uptime and both radios across several 15-second reports. Stop with Ctrl-C before starting another instance. Keep the pairing file. If replacing a prior installation, preserve its pairing rather than adopting the same MAC twice.

To check an existing installation without contacting the controller, run `./agent -check "$(cat controller)" ./pairing.json`. This checks the saved device, endpoint, pairing format, both broadcast mappings and optional parent map. In PSTA mode it checks whether each locally associated client has an authorized proxy. A new client may still be joining. Repeat a failed check after association settles. No local check proves that the controller still accepts the pairing key or that a client's applications work.

For parent identification, place an optional `parents.json` beside `pairing.json`. Use lowercase BSSIDs as keys and corresponding AP device MACs as values. For example, with synthetic addresses:

```json
{"02:00:00:00:01:02":"02:00:00:00:01:01"}
```

Obtain the pairs from each parent's SSID details in UniFi or from `vap_table[].bssid` and `mac` on that parent's device record. Refresh the map and restart after BSSID changes. Unknown parents are omitted.

## 3. Start on boot

Inspect existing JFFS scripts and configs before enabling Merlin's global custom scripts setting. Keep other hooks intact. If there is no existing hook:

```sh
cd /jffs/merlin-unifi
test ! -e /jffs/scripts/services-start && cp -p services-start /jffs/scripts/services-start
```

If you already have a hook, add a call to `/jffs/merlin-unifi/services-start` before it exits instead. Enable custom scripts through Merlin, then run `/jffs/merlin-unifi/services-start`. Verify the running executable using `readlink /proc/<pid>/exe` and the controller. A lock prevents duplicate agent starts.

## 4. Optional management

[Channel surveys](surveys.md) have a separate permission. They work with or without radio management.

Monitoring is the default. Use `-manage` before the controller address in the foreground, or create `manage.enabled` in the installation directory before startup. The independent 2.4 GHz radio accepts fixed channels 1, 6 and 11 at 20 MHz. Auto leaves the current channel alone. Custom power sets a cap subject to driver limits. Auto releases the previous agent cap. Both client interfaces accept BSS Transition changes for a matching SSID.

Only if you want UniFi to control SSID visibility and intra-BSS isolation as well, use both `-manage -manage-bss` or create both `manage.enabled` and `manage-bss.enabled`. These settings can hide a broadcast or change whether peers can communicate. Intra-BSS isolation does not enforce VLAN or guest-network isolation. Verify `wl -i eth5 closed`, `wl -i eth5 ap_isolate` and the same commands on wl1.1. These controls have only been tested with simulated writes.

The agent acknowledges configuration versions even for unsupported settings. Always check actual Merlin values. No controller change writes NVRAM. Supported radio settings are reapplied after startup. Removing opt-in files takes effect when the agent restarts. It does not undo previously applied runtime values.

## Removal

If PSTA is active, [disable it first](psta.md). Remove only the startup call or hook you installed. Stop the exact agent process after confirming its executable path. Restore desired radio settings through Merlin. Forget the device in UniFi before deleting its private pairing file and the installation directory. The agent deliberately ignores remote reset and upgrade commands.
