# Security

Run only on a trusted management network. The agent runs with router privileges and sends station MAC addresses, SSIDs, link statistics and device information to the configured private IPv4 address on TCP 8080. It does not need a UniFi administrator password or API key. It ignores controller redirects and does not execute arbitrary controller commands.

Initial adoption uses UniFi's publicly known bootstrap value. It cannot authenticate the first controller. Isolate that exchange from untrusted hosts and verify the device MAC and controller before enabling changes. The transport is HTTP with encrypted UniFi inform messages. After pairing, radio writes require AES-GCM and explicit local opt-in. The agent rejects a switch back to CBC once GCM is negotiated. These checks do not protect against a compromised controller. With `-allow-survey`, the controller can request short off-channel measurements. The agent enforces the driver channel list, a local timeout and a five-minute interval between remote requests.

Optional [Environment reports](docs/surveys.md#optional-environment-reports) can send nearby Wi-Fi broadcast names and BSSIDs to the paired controller. Enabling surveys alone keeps this reporting off. The agent does not save these observations on the router or print them in survey logs.

The controller can send sensitive configuration in an inform reply. The agent stores the pairing key, device identity, controller endpoint, matching WLAN identifiers and selected settings. Keep the installation directory private (0700), the pairing file private (0600), and router backups protected. Never post pairing data, raw inform messages, WLAN keys, logs containing MAC addresses or network inventories in issues.

The [mesh bundle](docs/mesh.md) requires the existing GCM pairing and a local parent and VLAN selection. The hidden mesh profile arrives over the authenticated inform channel. The helper uses a private RAM directory, briefly sets the uplink credentials in Merlin’s runtime configuration, restores the normal key after authentication and keeps the mesh SSID until fallback. It never requests an NVRAM commit. Avoid concurrent firmware settings saves. A save by another process can persist runtime variables. Keep the untagged parent network outside the client bridge. If you configure a second parent, confirm the same tagged client LAN on both. A local change request can interrupt wireless access. The guard checks both the new radio association and a fresh authenticated report for the target BSSID.

The PSTA helper accesses a model-specific driver ABI. Do not remove its compatibility checks. Keep a recovery path available before trying it. Never test a radio change across your only remote connection without a working rollback.

Use GitHub's private vulnerability reporting on this repository for security issues. Include the affected commit, router model, firmware family, and a description without secrets.
