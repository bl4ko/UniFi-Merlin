# RT-AC86U boot recovery

The agent and the mesh service install on JFFS. They work with the tested Merlin build without flashing a new image. This optional source change adds one recovery step to the firmware. It carries no site settings, binaries, radio driver changes or pairing keys.

Merlin's connection monitor expects the primary station's SSID to match its current mesh association. If another service saves that temporary value to NVRAM, a reboot can start on the mesh SSID with the ordinary Wi-Fi key. The agent needs its ordinary uplink first to get a fresh mesh profile.

The boot check runs after JFFS is available and before `init-start`. It only considers the RT-AC86U repeater layout, a local `mesh.json`, no live mesh runtime, WPA2/AES and a primary SSID in the controller's mesh format. Both stored copies of the ordinary network must match. It restores the station key if needed, verifies the write and then restores the SSID. It never requests an NVRAM commit. A failed check is logged without the credentials. Avoid saving firmware settings during mesh operation even with this change.

## Build privately

Use a clean checkout of the [RT-AC86U firmware fork](https://github.com/bl4ko/asuswrt-merlin-ac86u/tree/ba7bc82e112b0b02c32707ae988ded0fd4703927). It is based on Merlin 386.14_2. Review that fork's network restrictions, security limitations and vendor licenses before building. Its router-origin firewall rules are site-specific. Review and adapt them to your management network before any hardware trial.

Run these commands from the UniFi-Merlin working directory. Set `FW` to an unused path on a build disk with sufficient space. The launcher requires a complete Git directory in the firmware checkout and a Linux Docker volume with a case-sensitive filesystem.

```sh
git clone --branch rt-ac86u --single-branch https://github.com/bl4ko/asuswrt-merlin-ac86u.git "$FW"
git -C "$FW" switch -c build/merlin-uplink ba7bc82e112b0b02c32707ae988ded0fd4703927
sh firmware/prepare.sh "$FW"
git -C "$FW" diff --check
git -C "$FW" add -- release/src/router/rc/init.c release/src/router/rc/merlin-boot.h
git -C "$FW" commit -S -m 'fix(boot): restore a saved mesh station profile'
(cd "$FW" && BUILD_JOBS=4 bash tools/build-rt-ac86u)
```

The launcher builds the local commit with its pinned HND toolchain. Check `artifacts/<commit>/SHA256SUMS`, the installed root filesystem and the final router executable. The simulated tests in `make test` cover profile selection, inconsistent backups, failed writes and readback. A compiled image still requires a physical boot and recovery test. Keep the existing firmware available. Never flash the bootloader-containing `_cferom_ubi.w` variant or a UniFi image on the router.

## Build verification

An RT-AC86U build from the pinned base passed the fork's filesystem checks. The compiled recovery tests also passed as 32-bit ARM code using the HND toolchain. Reading the generated SquashFS back confirmed the recovery messages in `sbin/rc`. The `wl`, `dhd`, `nas`, `wlconf` and `dhd.ko` files matched the corresponding files on the running router byte for byte. The new image has not been flashed or booted on hardware.

## Radio support in this source tree

The build uses precompiled Broadcom components for radio configuration and authentication. The `nas_arm_94908hnd` build copies the prebuilt NAS executable when the NAS source is absent. Setting `RTCONFIG_FBT` alone cannot build the missing fast-transition implementation. The tested driver rejected reads of `fbt`, `fbt_mdid` and `fbt_over_ds`, and the running network interfaces had no `phy80211` device. The client broadcasts support BSS Transition. No fast-transition key handoff has been demonstrated.

The radio utility lists spectrum analyzer mode 14. A short capture on an idle 2.4 GHz radio returned `Unsupported` and zero bytes. The [channel surveys](surveys.md) use the working CHANIM interface. They report airtime and interference. They cannot reconstruct a frequency spectrum from those counters.
