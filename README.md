# UniFi-Merlin

[![CI](https://github.com/bl4ko/UniFi-Merlin/actions/workflows/ci.yml/badge.svg)](https://github.com/bl4ko/UniFi-Merlin/actions/workflows/ci.yml)
[![License](https://img.shields.io/badge/license-GPLv3%2B-blue.svg)](LICENSE)

Monitor an ASUS RT-AC86U repeater in UniFi Network while keeping Asuswrt-Merlin installed. A standalone Go agent reports the radios and clients. An optional Broadcom proxy station service (PSTA) can preserve client MAC addresses across a wireless uplink.

**Experimental community project.** UniFi displays the ASUS as an AC HD (U7HD) with a compatibility firmware version. Use Merlin for the real model, firmware, administration and recovery. **Never install a UniFi firmware image on an ASUS router.** This project is independent of ASUS and Ubiquiti.

## What works

| Capability | Status |
| --- | --- |
| Adoption and monitoring | Inform protocol, persistent pairing, CPU, memory, uptime, load and client associations |
| Wireless uplink | Parent AP, signal, link rates and traffic with an optional local BSSID map |
| Air Stats | Per-band packets, bytes, drops, retries, power target and channel utilization |
| Wi-Fi Experience | Estimated client, radio and device scores from measured signal, rates, retries and drops |
| AirView | CHANIM airtime and interference for measured channels. Opt-in passive surveys on both bands, one channel at a time |
| Radio controls | Opt-in 2.4 GHz channels 1, 6 or 11 at 20 MHz, 6–14 dBm power cap and 802.11v BSS Transition |
| Additional controls | Opt-in SSID visibility, intra-BSS isolation, proxy ARP and 2.4 GHz DTIM with readback and rollback |
| Direct PSTA | Optional two-layer driver configuration, supervised recovery to Merlin's wireless bridge |
| Native UniFi mesh, 802.11r, verified 802.11k neighbor lists, raw RF spectrum analysis | Unsupported |
| VLAN trunking, extra SSIDs, password provisioning, firmware upgrades and remote resets | Unsupported |

The 5 GHz client radio shares a channel with its wireless parent. PSTA addresses MAC translation. It cannot provide independent airtime or force a client to roam. UniFi may associate a client with the parent AP because both devices see the same MAC.

## Quick start

The tested layout is an ARM64 RT-AC86U running Merlin 386.14-based firmware in repeater mode. Both client bands repeat the same SSID over a 5 GHz uplink. Other layouts and models are unverified.

Build on a workstation with Go 1.24 or newer, Make, Zig, tar and shasum.

```sh
make package
```

The archive is `build/UniFi-Merlin-arm64.tar.gz`. For a read-only hardware check, copy the archive to a private directory on the router over verified SSH, extract it there and run:

```sh
./agent -check
```

The check reads local status without sending data or changing radios. Review [security](SECURITY.md) before pairing. Follow [installation and recovery](docs/install.md) for a foreground trial, startup and removal. Start with monitoring. [Passive channel surveys](docs/surveys.md) require a separate opt-in. [PSTA](docs/psta.md) is a disruptive experiment.

## Development

```sh
make test
make test-boot
make package
```

The tests use ShellCheck and Docker. The isolated boot test exercises the actual startup scripts with mocked drivers. On Linux, `make package ARM_CC=aarch64-linux-gnu-gcc` can replace Zig with a static cross compiler and ARM64 libc headers. The project includes source and router scripts. It does not redistribute Merlin or proprietary drivers.

See [implementation and validation](docs/design.md) for counter semantics, test coverage and the hardware constraints on future work.

## License and credits

GNU GPL version 3 or later. See [LICENSE](LICENSE) and [NOTICE](NOTICE). This work draws on [openUF](https://github.com/yesrab/openUF), including its UniFi protocol documentation and experience scoring, and the [Asuswrt-Merlin](https://github.com/RMerl/asuswrt-merlin.ng) driver interfaces.
