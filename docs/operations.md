# Check and upgrade a paired router

These checks apply to UniFi-Merlin v0.1.0-alpha.2 on the RT-AC86U. The software runs on JFFS. Use Merlin to check the installed firmware. UniFi shows a compatibility model and version.

## Check service and client traffic

Run this read-only check over verified SSH. It reads the saved pairing and local radio state without sending a report or starting a survey.

```sh
cd /jffs/merlin-unifi || exit 1
./agent -check "$(cat controller)" ./pairing.json
./dhdmode status
./dhdmode wl -i eth6 wet_enab
./dhdmode wl -i eth6 psta
```

1. **Check both broadcasts.** Expect `Matching broadcasts 2`. Clients use eth5 on 2.4 GHz and wl1.1 on 5 GHz. The latter shares its channel with the eth6 uplink.
2. **Check the active path.** The last two commands read the radio's WET and PSTA flags. Both should match the host driver values below. On mesh, check the parent and report age twice, about 30 seconds apart. Confirm that UniFi received new reports for the adopted LAN address. A successful local check alone cannot establish that the controller still accepts the pairing.
3. **Check a real client.** While an associated client transfers data, confirm traffic in both directions. On mesh, verify its own MAC on the tagged client LAN. A gateway ping from the router tests only the router's path. A DHCP lease can retain the client's identity even when the bridge translates its source MAC.

| Uplink | Host driver | What to verify |
| --- | --- | --- |
| [Four-address mesh](mesh.md#enroll) | `wet=0 psta=0` | `AUTHORIZED` and `DWDS_ACTIVE` on the selected parent. Only the tagged `umesh-data` uplink joins br0. The parent can have an empty downlink list. |
| Ordinary repeater (WET) | `wet=1 psta=0` | The ordinary parent, lease, gateway and both broadcasts work. Translation can expose a roaming client's IP under two MACs. Investigate both before changing DHCP. |
| [Proxy stations](psta.md#recovery) | `wet=0 psta=1` | Each client needs its own authorized upstream proxy. A stalled proxy can affect one client while management stays online. |

## Interpret UniFi warnings and missing data

| Symptom | First check |
| --- | --- |
| WiFi Impersonation | Match the observed BSSID, network name, channel and security to the active broadcast. Check the reporting AP and the last sighting time. [Peer discovery](mesh.md#optional-peer-discovery) identifies the ASUS to its neighbors. The [Environment inventory](surveys.md#identify-other-aps-at-your-site) identifies neighbors to the ASUS. Keep detection enabled and investigate unknown addresses. |
| AirView shows only a few rows | Check sample ages and the last completed survey. Off-channel samples expire after 24 hours. [Survey coverage](surveys.md#check-for-a-partial-sweep) and [raw spectrum support](hardware.md#why-airview-can-look-empty) are separate questions. |
| Blank retry or stream counts | Compare several reports during client traffic. A restart resets the retry baseline. Missing rate sets can leave stream counts blank. See [counter definitions](design.md#reading-the-numbers). |
| Configuration matches but a setting differs | The pending count previews all supported controls, even those without local permission. Inspect the read-only comparisons and [radio measurements](hardware.md#what-the-two-radios-advertise) separately. |

Keep [pairing data and network identifiers](../SECURITY.md) private. A useful report includes the actual model, Merlin and radio versions, package version, uplink mode, affected band and redacted observations.

## Upgrade a paired installation

Expect a Wi-Fi interruption and arrange local recovery access. For an alpha.1 mesh upgrade, keep the single-parent configuration until the new package works. The startup hook and mesh guard changed in alpha.2.

1. **Stage the release.** Follow the [archive and file checks](install.md#1-check-the-router) using a separate, new private directory on JFFS. Keep the current installation intact. For mesh, choose `UniFi-Merlin-mesh-arm64.tar.gz`. Check free space, ownership and permissions before running the staged `./agent -check`. The startup hook always uses `/jffs/merlin-unifi`.
2. **Return to WET.** If peer discovery is active, [withdraw it](mesh.md#optional-peer-discovery) while the paired mesh service still runs. Verify both announcements are absent. Follow [mesh recovery](mesh.md#security-and-recovery) or [PSTA recovery](psta.md#recovery) as applicable. Verify WET and real client traffic. Wait for the worker, timer and any supervisor to exit before moving the old private runtime directory aside. Never overwrite an active guard.
3. **Preserve the installation.** Verify the running process with `readlink /proc/<pid>/exe`, stop only that agent and confirm it exited. Keep the old directory and the original JFFS startup hook as private backups. Preserve `controller`, `pairing.json`, any `parents.json`, `mesh.json` and `environment.json`, and the intended management and survey permissions. Keep private files mode 0600. Leave `mesh.enabled`, `psta.enabled`, `peer.enabled`, temporary profiles and runtime state out of the replacement.
4. **Start on the ordinary link.** Put the checked bundle and private settings in `/jffs/merlin-unifi` with directory mode 0700. Run the paired check. Update the [startup hook](install.md#3-start-on-boot) without overwriting other scripts. Start the service once and repeat the checks above. Keep the existing adoption.
5. **Restore optional features.** Follow [mesh enrollment](mesh.md#enroll) or [PSTA enrollment](psta.md#trial-and-enrollment) only after WET passes. Verify client traffic before approving. Re-enable peer discovery only after mesh is active. Check both broadcasts at the receivers.

If verification fails, withdraw any active peer announcements and complete recovery to WET before replacing files again. Restore the previous package, its compatible private settings and its startup hook with the agent stopped. Recheck the ordinary link before re-enrolling. If recovery is incomplete, preserve the guard and use local access. Physical power-cycle recovery remains unverified.
