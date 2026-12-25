# RT-AC86U radio limits

These results apply to [v0.1.0-alpha.2](https://github.com/bl4ko/UniFi-Merlin/releases/tag/v0.1.0-alpha.2) on one RT-AC86U running Merlin 386.14_2 in 5 GHz repeater mode with an active [mesh uplink](mesh.md). The Broadcom radios ran firmware 10.10.122.20 with DHD 1.363.45.84015. A different driver or radio firmware needs its own checks.

| Question | Result on this build |
| --- | --- |
| Can UniFi display airtime on other channels? | Yes. A guarded survey refreshed 29 channels and 68 channel-width rows. |
| Can it show raw FFT data? | No verified source. A spectrum capture on idle 2.4 GHz returned `Unsupported` and zero bytes. The 5 GHz uplink was left alone. |
| Can a phone move between APs? | Yes. Both client broadcasts advertised 802.11v BSS Transition. The phone decides when to roam. |
| Can it use 802.11r fast transition? | No working AP support on the tested stack. Both radios rejected the fast-transition queries. |
| Can it return an 802.11k neighbor list? | Unverified. The driver accepted the feature bit in a separate test but returned no entries after insertion. |
| Can UniFi provision everything? | The service applies [selected controls](install.md#4-optional-management). It can report matching configuration versions while other settings differ. |

## What the two radios advertise

The [Broadcom chip IDs](https://github.com/Asuswrt-Merlin/asuswrt-merlin.ng/blob/6a5df61aab6f3fa2dffc518994d42e4f2a27fb2b/release/src-rt-5.02hnd/bcmdrivers/broadcom/net/wl/impl51/main/src/include/bcmdevs.h#L371-L372) identify a BCM4365E on 2.4 GHz and a BCM4366E on 5 GHz. The latter runs both the mesh station on eth6 and the client broadcast on wl1.1. They share one channel and airtime. The independent 2.4 GHz broadcast uses eth5.

The table compares the last authenticated settings with driver reads and the local beacon and probe response templates. The test did not obtain an independent over-the-air capture.

| Feature | Controller request | 2.4 GHz | 5 GHz client broadcast |
| --- | --- | --- | --- |
| BSS Transition (802.11v) | Enabled | Advertised | Advertised |
| Neighbor report (802.11k) | Disabled | Beacon measurements only | No radio measurement element |
| Fast transition (802.11r) | Disabled | No FT suite or mobility domain | No FT suite or mobility domain |
| WMM power save (U-APSD) | Disabled | Advertised | Advertised |
| Protected management frames (PMF) | Optional | Optional | Disabled |
| DTIM period | 1 on 2.4 GHz, 3 on 5 GHz | Driver 1, beacon template 3 | Driver and beacon template 3 |

The site had fast roaming disabled. Missing FT elements are expected in that configuration. The separate `fbt` and `fbt_cap` queries returned `Unsupported` on eth5, eth6 and wl1.1. No forced handoff was attempted.

The 2.4 GHz DTIM discrepancy persisted after a survey. To resolve it, use an independent receiver in range of the 2.4 GHz broadcast. Match the current BSSID and channel. Read the **DTIM Period** in the TIM element of several consecutive beacons. **DTIM Count** gives the number of beacons until the next DTIM. Without a matching beacon, the transmitted period remains unknown.

In an earlier test, changing U-APSD required taking the radio down. Schedule changes to the shared radio only with a recovery path.

The paired `-check` command reads the driver and compares supported settings without sending an inform. A zero pending count covers writable settings only. To reproduce the driver checks from the installation directory, run the following read-only commands. An unsupported query can return a nonzero status.

```sh
./agent -check "$(cat controller)" ./pairing.json
for radio in eth5 wl1.1; do
    for field in fbt fbt_cap rrm wnm wme_apsd mfp dtim; do
        printf '%s %s\n' "$radio" "$field"
        ./dhdmode wl -i "$radio" "$field"
    done
done
```

For the separate template check, `beacon_info -r` and `probe_resp_info -r` expose local frame bytes. Keep raw dumps private. The [Broadcom header](https://github.com/Asuswrt-Merlin/asuswrt-merlin.ng/blob/6a5df61aab6f3fa2dffc518994d42e4f2a27fb2b/release/src-rt-5.02hnd/bcmdrivers/broadcom/net/wl/impl51/main/src/common/include/proto/802.11.h) defines bit 1 of Radio Measurement Capabilities for neighbor reports, bits 4 and 5 for beacon measurements and bit 19 of Extended Capabilities for BSS Transition. The 2.4 GHz measurement mask was `0x30`. [Peer discovery](mesh.md#optional-peer-discovery) helps UniFi identify APs. A phone uses a separate 802.11k request to obtain a neighbor list.

## Why AirView can look empty

[Channel reports](../spectrum.go#L128-L149) omit readings older than 24 hours. Normal monitoring refreshes the operating channels. About 73 hours after the previous full sweep, Network had just five width rows across the two operating channels. One [passive survey](surveys.md#run-one-survey) refreshed the controller in about 43 seconds while both client radios were idle and the mesh stayed associated.

| Band | Fresh 20 MHz readings | 40 MHz rows | 80 MHz rows | Total rows |
| --- | ---: | ---: | ---: | ---: |
| 2.4 GHz | 13 | 13 | 0 | 26 |
| 5 GHz | 16 | 14 | 12 | 42 |

Each row carries a channel, width, center frequency, utilization and interference. Wider rows reuse the primary-channel sample. The table contains no power measurements for individual frequency bins. The driver tool lists a mode 14 spectrum diagnostic, but the idle-radio test returned no data. The separate `spect` command controls 802.11h. The `phy_rxiqest` diagnostic reports a noise level in dBm. A working FFT display would require a verified source of spectral samples and a compatible display path.

## What another firmware build could change

The running `wl`, `wlconf` and `nas` files matched the corresponding Merlin prebuilt files byte for byte. The [NAS build](https://github.com/Asuswrt-Merlin/asuswrt-merlin.ng/blob/6a5df61aab6f3fa2dffc518994d42e4f2a27fb2b/release/src/router/nas_arm_94908hnd/nas/Makefile#L36-L49) mentions an FT option, but the published model tree lacks the required NAS sources and copies a prebuilt executable. The [DHD build](https://github.com/Asuswrt-Merlin/asuswrt-merlin.ng/blob/6a5df61aab6f3fa2dffc518994d42e4f2a27fb2b/release/src/router/hnd_dhd/Makefile#L36-L86) likewise uses a prebuilt object. Repacking these parts can improve installation or [boot recovery](firmware.md). It leaves the same radio and authentication interfaces in place.

The [OpenWrt roaming plugin](https://github.com/d-malinowski/unifi-openwrt-roaming/blob/bc85c91bec0c3c9100b584ef18d5d47fb88d317c/README.md#requirements) requires hostapd or wpad. The ASUS uses NAS. The tested system exposed no cfg80211 radio interfaces. The [OpenWrt BCM4908 target list](https://github.com/openwrt/openwrt/blob/f5545b5f381cb9498fc3da8f0a44c3f43e33e0c0/target/linux/bcm4908/image/Makefile) has no RT-AC86U image. Linux 6.18 [recognizes both chip IDs](https://github.com/torvalds/linux/blob/v6.18/drivers/net/wireless/broadcom/brcm80211/brcmfmac/pcie.c#L103-L108), but its [interface creation path](https://github.com/torvalds/linux/blob/v6.18/drivers/net/wireless/broadcom/brcm80211/brcmfmac/cfg80211.c#L994-L1005) rejects WDS and mesh-point interfaces. The same driver [lists FT in its station path](https://github.com/torvalds/linux/blob/v6.18/drivers/net/wireless/broadcom/brcm80211/brcmfmac/cfg80211.c#L2167-L2178). Its [AP configuration path](https://github.com/torvalds/linux/blob/v6.18/drivers/net/wireless/broadcom/brcm80211/brcmfmac/cfg80211.c#L4658-L4691) lacks the corresponding FT-PSK case. A port would have to prove AP-mode FT and the existing four-address uplink independently.

Some gaps are software work. The driver reports `mbss8` capability with multi-BSS mode off. Extra SSIDs need per-network authentication, VLAN mapping and tests that clients cannot cross between networks. Credential rotation needs a way to undo a failed change after losing the only uplink. The current service deliberately limits mesh traffic to one tagged client LAN.
