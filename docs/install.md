# Install and recover

For an existing service, follow [the upgrade procedure](operations.md#upgrade-a-paired-installation) to preserve the pairing and recover the original uplink before changing the guard.

## 1. Check the router

Use a private working directory on a trusted workstation. Build from a reviewed commit or verify a release checksum. The controller must be reachable from the router at its private IPv4 address on TCP 8080. This release expects a WPA2/AES repeater, eth5 for 2.4 GHz, eth6 for the 5 GHz parent, wl1.1 for 5 GHz clients, and br0 for management.

On the workstation, set `ROUTER` to your verified SSH alias. Choose the base archive below or set `bundle=UniFi-Merlin-mesh-arm64.tar.gz` for the [mesh bundle](mesh.md).

```sh
bundle=UniFi-Merlin-arm64.tar.gz
```

For a downloaded release, put the chosen archive and the release’s `SHA256SUMS` in a new `build` directory. Verify the archive before extraction. Continue only if the selected filename reports `OK`. Skip this step for a local build.

```sh
(cd build && grep -F "  $bundle" SHA256SUMS | shasum -a 256 -c -)
```

Each archive has its own manifest for the files inside. Check space on JFFS first. The installation command stops if the directory already exists.

```sh
ssh "$ROUTER" 'df -h /jffs'
ssh "$ROUTER" 'umask 077; mkdir /jffs/merlin-unifi && cd /jffs/merlin-unifi && tar -xzf -' <"build/$bundle"
tar -xOzf "build/$bundle" SHA256SUMS
ssh "$ROUTER" 'cd /jffs/merlin-unifi || exit 1
openssl dgst -sha256 agent dhdmode services-start trial.sh LICENSE NOTICE
if test -f mesh.sh; then openssl dgst -sha256 mesh-profile mesh-radio mesh.sh; fi
if test -f parents.sh; then openssl dgst -sha256 parents.sh; fi'
```

Compare each digest with the archive’s manifest before executing anything. Older archives can preserve the builder’s numeric account IDs. As the router administrator, check ownership and permissions before enabling the startup script.

```sh
cd /jffs/merlin-unifi
umask 077
chown 0:0 agent dhdmode services-start trial.sh LICENSE NOTICE SHA256SUMS
chmod 700 agent dhdmode services-start
chmod 600 trial.sh LICENSE NOTICE SHA256SUMS
if test -f mesh.sh; then
    chown 0:0 mesh.sh mesh-profile mesh-radio
    chmod 700 mesh.sh mesh-profile mesh-radio
fi
if test -f parents.sh; then chown 0:0 parents.sh && chmod 700 parents.sh; fi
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

The optional broadcast controls require both `-manage -manage-bss` or both `manage.enabled` and `manage-bss.enabled`. They include SSID visibility, intra-BSS isolation, proxy ARP, BSS load advertisement and the independent radio's DTIM period. Isolation affects communication between peers. It cannot provide VLAN or guest-network separation. The paired `-check` command previews differences with all supported controls included. Values use driver units, including quarter-dBm for transmit power and a bit mask for WNM.

The paired check also compares read-only radio features with the last saved authenticated request. It lists WMM power save (U-APSD), protected management frames (PMF), the 802.11k neighbor-report bit and the 802.11r driver flag. An unavailable driver read or missing controller setting stays explicit. A neighbor bit alone does not establish that clients receive a usable list. A fast-transition flag alone cannot verify a handoff. The pending-change count covers writable controls only.

For optional client admission limits, use `-manage -manage-limits` or create both `manage.enabled` and `manage-limits.enabled`. The agent maps a matching UniFi station manager's enabled load-balancing limit to Broadcom's per-broadcast `bss_maxassoc`. This limits new associations. The agent sends no disconnect command. An existing client count above the target, an unexpected driver capacity or a locally changed limit stops the transaction. Only values from 1 to 64 are accepted. When the controller removes the limit, the agent restores 64 only for a limit it managed on that interface. Disable the policy in UniFi and check the readback before removing the opt-in. The 5 GHz station interface is never a target.

The agent reads the supported changes first, then verifies each write, the parent and gateway, both broadcasts and the client lists. If a write, readback, link check or pairing save fails, the agent attempts to restore the prior runtime values in reverse order. A terminated process or a hung kernel can prevent rollback. Inspect `wl -i eth5 dtim` and the `closed`, `proxy_arp` and `wnm` values on eth5 and wl1.1. For client isolation use `dhd -i eth5 ap_isolate` and `dhd -i wl1.1 ap_isolate`. Firmware value `wl -i eth5 ap_isolate` must stay at 1 on this build. It sends traffic to the host driver, where 0 allows forwarding and 1 requests isolation. Do not rely on the flag alone for security between untrusted clients. A local test verified DTIM, visibility and proxy ARP readback and restoration on the 2.4 GHz radio. U-APSD changes required bringing the radio down and are excluded.

At startup a paired agent requests the current configuration. It acknowledges supported settings after a successful transaction. UniFi can still show a matching configuration version for unsupported settings. Radio management uses runtime driver calls and rechecks the configuration every minute. Mesh enrollment separately updates temporary uplink variables as described in [mesh security](mesh.md#security-and-recovery). Removing radio management markers takes effect when the agent restarts. Previously applied runtime values remain in place.

## Removal

If peer discovery is active, [withdraw it](mesh.md#optional-peer-discovery) while the paired mesh service still runs. Then disable any active [mesh](mesh.md#security-and-recovery) or [PSTA](psta.md#recovery) deployment and verify the ordinary repeater link. Remove only the startup call or hook you installed. Stop the exact agent process after confirming its executable path. Restore desired radio settings through Merlin. Forget the device in UniFi before deleting its private pairing file and the installation directory. The agent deliberately ignores remote reset and upgrade commands.
