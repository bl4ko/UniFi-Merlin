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

Build with `make package-mesh` or verify the mesh archive from a release. This bundle contains the base agent plus `mesh.sh`, `parents.sh`, `mesh-radio` and `mesh-profile`. The latter runs as a 32-bit ARM process to use Merlin’s installed configuration library. The other binaries are ARM64. The toolchain container is only needed when building.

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

The paired `-check` command distinguishes an ordinary repeater connection from the primary or backup mesh parent. It compares the radio's four-address state, BSSID and channel to the local configuration. In mesh mode it checks the last accepted report and prints its age. The client flag means that both radio counters increased for an authorized client. A sleeping client can exchange control traffic. Verify data crossing the tagged link separately.

## Optional peer discovery

An adopted ASUS can still trigger WiFi Impersonation alerts. A nearby UniFi AP learns the owner of a broadcast from the frames it receives. The ASUS pairing and [Environment inventory](surveys.md#optional-environment-reports) alone do not tell that AP who sent the frames.

With `peer.enabled`, the mesh agent includes its own adopted LAN address in beacons and probe responses on eth5 and wl1.1. The model stays unspecified. Receivers may show **Unknown**. Anyone in radio range can associate both broadcasts with the same device. The announcement is public information and cannot authenticate an AP. This feature leaves alarm settings, Wi-Fi credentials, SSIDs, BSSIDs, channels and the mesh station unchanged.

Peer discovery is available in the v0.1.0-alpha.2 mesh bundle. It requires an enrolled mesh and two visible client broadcasts secured with WPA2-PSK and CCMP. Verify that the paired device, br0, eth5 and the LAN address in Merlin agree. Confirm the two client BSSIDs in UniFi. Keep recovery access available.

```sh
cd /jffs/merlin-unifi
umask 077
touch peer.enabled
./agent -check "$(cat controller)" ./pairing.json
```

The marker must be an empty file with mode 0600. The running agent checks it about once a minute after an authenticated report. It waits for active mesh, a stable parent and gateway connectivity. Each radio can be updated as soon as it is idle. A client on one band can delay that band's announcement. A conflict or disagreement between beacon and probe response on a radio stops the update. The agent checks both templates on both bands after each write and tries to withdraw new additions on failure. The driver changes are volatile. The marker lets the agent reapply them after mesh recovery.

Repeat the paired check until **both** announcements are present. Verify fresh observations in UniFi's neighboring APs and channel data for each band. Match the actual device address, BSSID, channel and security. Off-channel observations can take an hour or more. Old impersonation records can remain visible. Check their last-seen times and new events. Investigate any unknown address separately. Keep detection enabled.

To withdraw, run `rm peer.enabled` while the paired mesh agent is running. Allow another check interval and confirm both announcements are absent with the paired check. Do this before stopping the agent or changing the client network. If the agent stopped first, the driver can retain the elements. To let the agent remove them, start it with the marker in place, wait for a successful discovery check and remove the marker while it runs. A wireless restart also clears these volatile settings and interrupts clients and the uplink. Arrange local recovery access before restarting wireless.

## Optional backup parent

Two-parent failover is available in v0.1.0-alpha.2. The original single-parent file remains valid. Add the second AP's ordinary 5 GHz BSSID to `parents.json`. Both parents must have a wired uplink, the same mesh credentials and the same tagged client LAN. Pin each device MAC, mesh BSSID and non-DFS primary channel in `mesh.json`.

```json
{
  "parent": "02:00:00:00:01:01",
  "bssid": "02:00:00:00:01:03",
  "channel": 36,
  "vlan": 7,
  "backup": {
    "parent": "02:00:00:00:02:01",
    "bssid": "02:00:00:00:02:03",
    "channel": 44
  }
}
```

Check both channels against the driver plan. The router starts from whichever configured parent Merlin joined on its ordinary network. An unexpected BSSID, channel or conflicting controller preference stops activation. The two mesh BSSIDs must be distinct from the ordinary BSSIDs. Changing the parent configuration requires stopping mesh, completing recovery and re-enrolling. Never replace the code inside an active guard directory.

In two-parent mode, the guard keeps Merlin's `psta_monitor` paused while mesh is active. Otherwise it withdraws the management address on the first missed association and can restart both radios before failover. A separate local timer waits for the mesh supervisor and invokes WET recovery if it exits while armed. Recovery resumes the stock monitor before restarting wireless. Check the PIDs in `timer.pid` and `supervisor.pid`. Both processes must stay running. The single-parent path resumes the stock monitor after association.

After enrollment, three consecutive failed local link checks permit one attempt on the other parent. The worker checks the raw interface filters and removes the tagged bridge port before switching. It uses the running authenticator. It does not keep a backup copy of the mesh password. A replacement must match the pinned channel and BSSID and have a signal of at least −78 dBm. It must pass authorization, four-address forwarding, two independent ARP probes, gateway reachability and both broadcast checks. The switch worker has 50 seconds. A failed switch or another local link failure within five minutes can temporarily return the router to WET.

A verified replacement stays connected during a controller outage. The agent reports the new parent when contact resumes. An old report for the previous parent cannot confirm the new one. Peer discovery waits for a new authenticated report on the current parent.

For a **disruptive** controlled switch after enrollment, use `touch /tmp/merlin-mesh/change` with local recovery access. The guard checks the request on its next pass. Wait for a new timestamp in `changed` and check `peer`, `channel`, `inform` and `sh mesh.sh health`. The third field of `inform` identifies the mesh BSSID in two-parent mode. The traffic flag resets on a parent change or agent restart. Verify real client traffic separately. A failed preflight can leave the original healthy link in place. If `restored` appears, check the WET fallback before trying again.

After a live loss of association on one RT-AC86U, the backup passed gateway checks after eight seconds. Switching back was a separate manual action. This tests the ASUS station's ability to recover. A parent power failure, simultaneous network outage or change of channels can behave differently. See [measurements and limitations](design.md#two-parent-test).

## Security and recovery

The agent takes the profile from an authenticated GCM response. The temporary file lives in a private directory in RAM. The helper briefly sets the station credentials for Merlin’s NAS process. It restores the original key after authentication and removes the temporary profile. The station SSID stays at the mesh name while connected because Merlin’s connection monitor compares it with the associated network. The helper never calls `nvram commit`. Do not save unrelated firmware settings while running the experiment. Other processes can commit the runtime values.

Before connecting br0, the script detaches the raw radio, checks the authenticated peer and four-address mode, then requires replies from the original gateway to two distinct locally administered test MACs on the selected VLAN. It refreshes the gateway’s ARP mapping after the transition. The raw station stays unnumbered. The startup switch has an 80-second recovery deadline. First enrollment still requires approval, a recent authenticated report and client traffic.

### Controller and gateway outages

These changes require the updated agent, `mesh.sh` and `parents.sh` from this source tree. The alpha.2 package can clear enrollment after missed controller reports. If it already did so, verify the ordinary uplink, upgrade the service and [enroll again](#enroll). Never create `mesh.enabled` by hand.

On an active mesh, run `sh mesh.sh link` in the runtime directory to check local forwarding, the VLAN, parent authorization, four-address mode and both broadcasts. Use `sh mesh.sh health` to include a gateway ping. A failed ping or missed controller reports alone leave the link in place. The paired check still flags old or mismatched reports. During an outage, a successful local check cannot establish end-to-end connectivity. Check traffic separately when the gateway returns.

### Automatic recovery

A lost bridge, failed parent recovery or supervisor failure can still require Merlin's ordinary wireless service. The guard keeps verified enrollment and records the last recovery reason and uptime in `/jffs/merlin-unifi/mesh.last-recovery`. The file contains no profile or network identifiers.

Once an ordinary uplink to a configured parent can send authenticated reports again, the agent waits one minute before retrying. Repeated failures double the wait up to 30 minutes. The agent only retires a private runtime marked for retry after the previous processes have exited. Launch needs a fresh authenticated profile and the same parent, VLAN, gateway and radio checks as startup. A cold boot starts on WET and can request the profile on first contact. The router cannot establish a new mesh without controller access after a reboot.

### Stop mesh

To stop an active mesh, run `touch /tmp/merlin-mesh/stop` and wait for `/tmp/merlin-mesh/restored`. This clears enrollment and interrupts Wi-Fi. If the router is already back on WET and waiting to retry, remove `mesh.enabled` in the installation directory to cancel automatic startup. Verify that the marker is absent before maintenance.

If WET reconnects without a DHCP gateway, the guard tries the original ordinary parent and channel once after about 20 seconds. It never sets a static address. Verify WET, the gateway and the client broadcasts. Preserve the runtime directory during operation. After a deliberate stop, verify the worker, timer and any supervisor have exited before moving the old private runtime directory aside for a new enrollment. Remove `mesh.json` to stop advertising mesh on the next agent start. If the guard is unavailable, use local recovery access to remove only `mesh.enabled` and reboot into the original repeater setup.

Automatic startup and recovery are tested in simulation. Physical power-cycle recovery remains unverified. Disable mesh before attaching Ethernet, changing the client network or replacing the parent.
