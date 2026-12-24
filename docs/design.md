# Implementation and validation

The agent sends an inform about every 15 seconds to the configured controller. A new device uses the UniFi bootstrap exchange. The assigned pairing key is bound locally to the controller address and LAN MAC. A controller response can supply settings for matching SSIDs. Commands to flash, reset or run arbitrary programs have no handler. Monitoring works with Merlin’s built-in wireless bridge, PSTA or the mesh uplink.

## Reading the numbers

- Air Stats uses the client-facing interfaces in `/proc/net/dev`. On the repeated band the physical interface carries the backhaul. The agent reports that traffic separately to avoid counting the same packet twice.
- Broadcom includes all AP broadcasts in each station's transmit totals. The agent prefers unicast transmit bytes and packet counts for each client. The radio totals still include broadcast traffic. Hardware chain masks give the radio's MIMO capacity. The 5 GHz radio reports the driver's VHT mode. A station's stream count comes from complete HT or VHT rate sets. It describes the supported streams on that link. A particular packet can use fewer streams. Missing or inconsistent rate sets leave the value blank.
- A PSTA uplink often carries management data on a virtual station while the physical station sees basic-rate frames. When a single active proxy matches the LAN MAC and is authorized on the current parent, the agent uses its last TX and RX rates. Those rates describe the sampled link. Actual throughput depends on airtime and retransmissions.
- Retries and unicast successes accumulate from authorized clients in memory. Frames between the last poll and disassociation can be missed. Restarting the process resets the baseline. UniFi calculates deltas and cannot reconstruct missing history. Check `stat.wireless.by_radio_name` in the device API or `wirelessBySiteByDevice` in Network 11 history.
- Wi-Fi Experience estimates use signal-to-noise ratio, last link rates, and unicast retries and drops in the last completed minute. The agent omits clients without signal measurements from the average. Merlin lacks equivalent TCP and Wi-Fi latency metrics. See [openUF's legacy thresholds](https://github.com/yesrab/openUF/blob/21505ccca65862301915c084b91b7e8078691d45/openuf/satisfaction.lua).
- [AirView](surveys.md) uses Broadcom CHANIM v2 via a read-only ARM64 ioctl. The command-line tool only returns the primary channel. Interference is the share of airtime attributed to other BSSs, uncategorized frames and non-packet energy. The noise floor is measured in dBm and never sent as a percentage.
- With Environment reporting enabled, the agent reads Broadcom's version 109 beacon records after a successful passive visit and groups them by radio for `scan_radio_table`. It includes no packet payloads or raw information elements. Guarded hardware surveys on the RT-AC86U populated the Network 11 Environment view on both bands. A second SSID on an existing site AP initially appeared as an unknown peer. Use the [site broadcast inventory](surveys.md#identify-other-aps-at-your-site) when a parent has more than one network.
- On this HND platform, firmware `ap_isolate=1` is [AP_ISOLATE_SENDUP_ALL](https://github.com/bl4ko/asuswrt-merlin-ac86u/blob/cb964e6e04eedbf728b812fad8ed266c43d22c48/release/src-rt-5.02hnd/bcmdrivers/broadcom/net/wl/impl51/main/src/common/include/devctrl_if/wlioctl_defs.h). A live trial changed and restored the host setting on eth5 while firmware remained at 1 and the other band stayed unchanged. Peer-to-peer packet filtering needs a separate client test.
- The independent radio accepted an online change to BSS load advertisement and restored the original value. The shared radio setting stayed unchanged. Verification covers driver readback. A separate beacon capture would be needed to confirm the client view.
- A live test on the idle 2.4 GHz broadcast changed the association limit from 64 to 63 and back. The global and 5 GHz limits stayed fixed. The controller cap uses admission control. UniFi firmware can remove idle clients for load balancing. The Merlin agent does not implement that eviction policy.
- UniFi can count a proxy as a client of the parent. Check the ASUS association table before treating a controller roam event as a physical handoff.

## Validation boundaries

The initial implementation was tested with a simulated router against UniFi Network 10.6 and with an RT-AC86U against Network 11. The public ARM64 build has also run on an RT-AC86U paired with Network 11. The controller stored 68 spectrum rows with percentage values and recorded a complete locally requested sweep. The controller rejected both of its scan commands with `InvalidTarget` on this wireless uplink. Hardware checks read local driver state. Automated tests cover the inform exchange, malformed packets, radio parsing, counter resets, control boundaries, startup and fallback. An isolated boot test cannot establish recovery after a real outage.

The [mesh pilot](mesh.md) used the controller-provisioned 5 GHz mesh profile, Broadcom DWDS and a single tagged VLAN. Two synthetic MACs each received three ARP replies. An independent LAN observation matched the Ethernet and ARP sender addresses for both test identities and two real clients. Both clients exchanged unicast data. Network reported `uplink.is_mesh_v3=true` and the correct parent. The U7 parent’s separate downlink list stayed empty. The ASUS reported an active DWDS station even though the physical interface’s `wds_type` was 0.

### Two-parent test

An RT-AC86U used two wired U7 parents on different 5 GHz channels with the same tagged client LAN. The first loss test exposed a race with Merlin’s repeater monitor. It withdrew the LAN address before failover. In two-parent mode the local supervisor now handles link recovery while the stock monitor is paused.

| Test | Result |
| --- | --- |
| Disconnect the ASUS station locally | The guard selected the backup automatically. Gateway traffic resumed after 8 seconds. The guard confirmed the new controller report after 27 seconds. |
| Keep the backup connected | The association lasted over an hour. A separate 10-minute sample received all 121 full-size replies. |
| Request a return to the first parent | The guard restored the original channel and confirmed the new report. The same client kept its LAN address. |

A wired observer sent one 1500-byte IPv4 ping per second to the router with fragmentation disabled. The loss test missed 8 of 125 replies in one gap. The controlled return missed 3 of 75 in one gap. Neither test powered off a parent or measured application interruption on a phone.

Both switches passed the tagged ARP tests with two distinct MACs. A client exchanged IP traffic over the tagged link on 5 GHz with the backup and on 2.4 GHz after the return. The LAN learned the client's original MAC on the expected VLAN. That client did not answer direct pings, so verification used bidirectional frame counts and the forwarding table. After the agent update a different client answered all six routed pings and Network reported two streams on each of two active Wi-Fi 5 clients. There was no tunnel or forwarding server.

On fallback, the agent reports the ordinary repeater BSSID so UniFi can clear the previous mesh peer. An isolated ARM64 test also covered ordinary, primary, backup and fallback reports, rejection of a stale peer and duplicate startup. The BusyBox tests cover low signal, missing four-address support, incorrect channels, failed VLAN probing, stale reports, supervisor failure and rollback.

## Limitations and future work

The [RT-AC86U hardware checks](hardware.md) compare controller requests with both client broadcasts and explain the limits of a firmware rebuild.

| Area | What is missing |
| --- | --- |
| Native mesh | Dynamic parent discovery, multi-hop links, wired failover and a hardware reboot test. Disconnect the mesh before attaching Ethernet. |
| AirView | Raw spectral data and non-Wi-Fi signal classification are unavailable. Some controller versions disable scan buttons for a wireless uplink. |
| Multiple networks | Only the configured tagged client VLAN reaches the bridge. Additional networks need separate bridges and isolation tests. |
| SSID or key changes | Transactional rotation of the shared client and uplink credentials with independent recovery. |
| Roaming | The driver accepted neighbor-report mode but returned an empty table after an insertion. Fast-transition controls were unavailable. BSS Transition alone leaves roaming decisions to clients. |
| Administration | Locate LED, client policies, minimum RSSI, steering, restart and signed agent upgrades require device-specific safeguards. |
| Firmware | The optional [firmware boot check](firmware.md) needs a physical reboot test. Distribution of firmware images requires separate review of vendor licenses. |

Please report hardware results with model, driver versions and redacted symptoms. Never upload router backups or pairing files.
