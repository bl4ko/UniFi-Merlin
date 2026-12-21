# Experimental UniFi mesh uplink

A single RT-AC86U joins a UniFi mesh parent without an Ethernet cable or a forwarding server. Its 5 GHz four-address wireless link carries **one tagged client VLAN**. Both broadcasts and the router’s management address stay on that client LAN.

```text
2.4 GHz clients ─ eth5  ─┐
                         ├─ br0 ─ umesh-data ─ 802.1Q ─ eth6 ─ UniFi mesh parent
  5 GHz clients ─ wl1.1 ─┘
```

The untagged mesh link must stay outside br0. The independent 2.4 GHz channel remains configurable. The 5 GHz client broadcast shares its parent’s channel and airtime.

**Enrollment interrupts Wi-Fi. Have a recovery path.** A local timer can restore the original wireless bridge (WET) after most failures. It cannot fix a kernel hang or a router that fails to boot.

## Requirements

- RT-AC86U with the tested Merlin 386.14 family, Broadcom radio build 10.10.122.20 and DHD 1.363.45.84015. The radio names and security checks are specific to this layout.
- A working 5 GHz WPA2/AES repeater, both client bands on the same SSID, no connected Ethernet cables, an authenticated UniFi pairing and a gateway that answers pings.
- The selected UniFi AP has mesh enabled, a running 5 GHz mesh BSSID and the existing client VLAN tagged on its uplink. Its ordinary BSSID must be the current repeater parent. Confirm the VLAN using your controller. Selecting the wrong VLAN can expose clients to a different LAN.
- No active PSTA trial or PSTA startup marker. Leave the firmware and its recovery services installed.

## Install

Build with `make package-mesh` or verify the mesh archive from a release. This bundle contains the base agent plus `mesh.sh`, `mesh-radio` and `mesh-profile`. The latter runs as a 32-bit ARM process to use Merlin’s installed configuration library. The other binaries are ARM64. The toolchain container is only needed when building.

Follow [installation](install.md) using `UniFi-Merlin-mesh-arm64.tar.gz`. Pair and verify monitoring first. Keep `pairing.json`, `controller` and `parents.json` private. When updating a prior install, keep the pairing and use the new startup hook. Do not overwrite an unrelated hook.

Use the parent’s device record in UniFi. In `parents.json`, map its ordinary 5 GHz broadcast BSSID to the device MAC. Create `mesh.json` beside it. Use the same device MAC for `parent` and the **5 GHz mesh BSSID** from `vwire_vap_table` for `bssid`. Use lowercase MAC addresses. These values are synthetic.

```json
{"parent":"02:00:00:00:01:01","bssid":"02:00:00:00:01:03","vlan":7}
```

Keep these files mode 0600. The mesh SSID and password come from the controller. Never put them into either JSON file.

## Enroll

1. Start the paired agent using the supplied startup hook, or launch it with `-mesh` before the controller address. The hook selects that flag when the mesh bundle and `mesh.json` are installed. Confirm the PID and executable path. End any earlier instance before switching versions.
2. In UniFi, enable the ASUS device’s mesh connection to the selected parent. Verify that both devices are online. Check the ordinary uplink with `./agent -check "$(cat controller)" ./pairing.json` in the installation directory.
3. Send `kill -USR2 <agent-pid>` to the verified process. A paired agent requests a fresh mesh profile. A missing, unsupported or mismatched profile prevents the switch. No site administrator credentials are needed on the ASUS.
4. After the wireless interruption, run the checks below. Enrollment has a **15-minute approval window** after the client bridge is ready. Wait for a real client to exchange data in both directions. Verify the client’s original MAC independently on the expected LAN. Confirm that UniFi sees the correct parent, both broadcasts and a fresh inform.
5. Only after these checks pass, run `touch /tmp/merlin-mesh/approved`. Wait for `/tmp/merlin-mesh/active` and `/jffs/merlin-unifi/mesh.enabled`. Never manufacture these two files. The guard requires three successful checks, recent controller contact and increasing transmit and receive counters from the same authorized client.

```sh
cd /tmp/merlin-mesh
sh mesh.sh health
./mesh-profile active
./dhdmode status
./dhdmode wl -i eth6 sta_info "$(cat peer)" | grep -E 'state:|flags '
cat inform
brctl show br0
cat /proc/net/vlan/umesh-data
```

Expected results include `wet=0 psta=0`, `AUTHORIZED` and `DWDS_ACTIVE`. The first number in `inform` is the router uptime at the last accepted mesh report. The boolean records whether a client exchanged traffic across two samples. The bridge should include `umesh-data`, with the configured VLAN, and exclude `eth6`. The physical interface can still report `wds_type=0`. Use the station flags, client MACs and traffic for verification.

## Security and recovery

The agent takes the profile from an authenticated GCM response. The temporary file lives in a private directory in RAM. The helper briefly sets the station credentials for Merlin’s NAS process. It restores the original key after authentication and removes the temporary profile. The station SSID stays at the mesh name while connected because Merlin’s connection monitor compares it with the associated network. The helper never calls `nvram commit`. Do not save unrelated firmware settings while running the experiment. Other processes can commit the runtime values.

Before connecting br0, the script detaches the raw radio, checks the authenticated peer and four-address mode, then requires replies from the original gateway to two distinct locally administered test MACs on the selected VLAN. It refreshes the gateway’s ARP mapping after the transition. The raw station stays unnumbered. The guard monitors the bridge, parent, client radios, controller and gateway. The startup switch has an 80-second recovery deadline. Loss of the VLAN bridge, repeated health failures, stale controller contact or missing enrollment approval trigger restoration.

To stop, run `touch /tmp/merlin-mesh/stop` and wait for `/tmp/merlin-mesh/restored`. Expect a Wi-Fi interruption. Verify WET, the gateway and the client broadcasts before removing anything. Preserve the runtime directory during operation. After a completed rollback, verify both worker and timer have exited before moving the old private runtime directory aside for a new enrollment. Remove `mesh.json` to stop advertising mesh on the next agent start. If the guard is unavailable, use local recovery access to remove only `mesh.enabled` and reboot into the original repeater setup.

After successful enrollment, startup begins on WET and requests a fresh profile from the paired controller. Automatic startup and rollback are tested in simulation. Physical power-cycle recovery remains unverified. This version pins one parent. Disable the mesh before attaching Ethernet, changing the client network or replacing the parent.
