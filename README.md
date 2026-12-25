# UniFi-Merlin

[![CI](https://github.com/bl4ko/UniFi-Merlin/actions/workflows/ci.yml/badge.svg)](https://github.com/bl4ko/UniFi-Merlin/actions/workflows/ci.yml)
[![License](https://img.shields.io/badge/license-GPLv3%2B-blue.svg)](LICENSE)

Connect an ASUS RT-AC86U running Asuswrt-Merlin to UniFi Network. The agent reports clients and radio measurements and can apply selected settings. An experimental [UniFi mesh uplink](docs/mesh.md) uses the parent's hidden 5 GHz network and carries one tagged client LAN with the original client MAC addresses.

**Experimental community project.** UniFi displays the ASUS as an AC HD (U7HD) with a compatibility firmware version. Use Merlin for the real model, firmware, administration and recovery. **Never install a UniFi firmware image on an ASUS router.** This project is independent of ASUS and Ubiquiti.

## What works

| Capability | Status |
| --- | --- |
| Adoption and monitoring | Inform protocol, persistent pairing, CPU, memory, uptime, load and client associations |
| Wireless uplink | Parent AP, signal, link rates and traffic with an optional local BSSID map |
| Air Stats | Per-band packets, bytes, drops, retries, power target and channel utilization |
| Wi-Fi Experience | Estimated client, radio and device scores from measured signal, rates, retries and drops |
| AirView | CHANIM airtime and interference for measured channels. Opt-in [passive surveys](docs/surveys.md) on both bands, one channel at a time. Separate opt-in for Environment reports |
| Radio controls | Opt-in 2.4 GHz channels 1, 6 or 11 at 20 MHz, 6–14 dBm power cap and 802.11v BSS Transition |
| Additional controls | Opt-in SSID visibility, intra-BSS isolation, proxy ARP, BSS load advertisement and 2.4 GHz DTIM. Separate opt-in for per-broadcast client limits |
| UniFi mesh v3 | Experimental four-address link with [automatic failover between two pinned parents](docs/mesh.md#optional-backup-parent), one tagged client VLAN and local recovery to WET |
| [Peer discovery](docs/mesh.md#optional-peer-discovery) | Opt-in announcement of the adopted ASUS address on both client bands for neighboring UniFi APs. Requires active mesh |
| Direct PSTA | Separate experimental mode. Individual proxy authorization can fail while management stays online |
| 802.11r, verified 802.11k neighbor lists, raw RF spectrum analysis | Unsupported |
| Extra SSIDs, multiple client VLANs, client password rotation, firmware upgrades and remote resets | Unsupported |

The 5 GHz client radio shares airtime and a channel with its parent. Clients make the final roaming decision. Use one uplink mode at a time. Mesh requires a tagged client network at the parent. PSTA can work on a regular Wi-Fi broadcast, with additional upstream associations.

Automatic parent failover was [tested on one RT-AC86U](docs/design.md#two-parent-test). Expect a short interruption during a switch. Controller support for the ASUS is unofficial.

Already paired? [Check the uplink, investigate a warning or upgrade the service](docs/operations.md).

## Quick start

The tested layout is an ARM64 RT-AC86U running Merlin 386.14-based firmware in repeater mode. Both client bands repeat the same SSID over a 5 GHz uplink. Other layouts and models are unverified.

Build on a workstation with Go 1.24 or newer, Make, Zig, tar and shasum.

```sh
make package
```

**[Download v0.1.0-alpha.2](https://github.com/bl4ko/UniFi-Merlin/releases/tag/v0.1.0-alpha.2)** for two pinned mesh parents, peer discovery, Environment reports, additional radio controls and station stream counts. See [tested radio limits](docs/hardware.md) for what the ASUS can advertise and what UniFi can change.

The base archive is `build/UniFi-Merlin-arm64.tar.gz`. For the complete mesh bundle, use `make package-mesh` with Docker. The [releases page](https://github.com/bl4ko/UniFi-Merlin/releases) has packaged builds when available. Choose one bundle and verify its SHA-256 checksum. Extract it in a private directory on the router over verified SSH. Run a read-only hardware check before installation.

```sh
./agent -check
```

The check reads local status without sending data or changing radios. Review [security](SECURITY.md) before pairing. Follow [installation and recovery](docs/install.md) for a foreground trial, startup and removal. Start with monitoring. [Passive channel surveys](docs/surveys.md) require a separate opt-in. Both [mesh](docs/mesh.md) and [PSTA](docs/psta.md) interrupt Wi-Fi during enrollment.

## Development

```sh
make test
make test-boot
make package
make package-mesh
```

The tests use ShellCheck and Docker. Isolated tests exercise startup and rollback with mocked drivers. The mesh bundle builds a 32-bit helper for Merlin’s own configuration library using a pinned AMD64 toolchain container. On Linux, `make package ARM_CC=aarch64-linux-gnu-gcc` can replace Zig with a static cross compiler and ARM64 libc headers. The [optional firmware boot check](docs/firmware.md) can recover a mesh SSID saved by a different service. The project does not redistribute Merlin or proprietary drivers.

See [implementation and validation](docs/design.md) for counter semantics, test coverage and the hardware constraints on future work.

## License and credits

GNU GPL version 3 or later. See [LICENSE](LICENSE) and [NOTICE](NOTICE). This work draws on [openUF](https://github.com/yesrab/openUF), including its UniFi protocol documentation and experience scoring, and the [Asuswrt-Merlin](https://github.com/RMerl/asuswrt-merlin.ng) driver interfaces.
