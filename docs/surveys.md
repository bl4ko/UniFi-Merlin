# Passive airtime surveys

The agent reads the RT-AC86U's channel interference monitor (CHANIM). Monitoring alone reads the existing driver cache. It never requests a channel change. UniFi Network can hide its scan controls for a wireless uplink. A local survey still populates the radio tables.

## Run one survey

On the router, in the installation directory, run `./agent -survey` to take new measurements. It runs locally and prints progress without contacting a controller. The next normal inform reads the results. On a wireless uplink tested with Network 11, controller requests returned `InvalidTarget`. The signal method below still produced a scan-in-progress indication, a fresh table and a completion timestamp. Use `./agent -check` to inspect counts and the oldest sample without starting a scan.

For controller requests, start the paired agent with `-allow-survey` or create `survey.enabled` in the installation directory before startup. A paired agent with this permission also accepts `SIGUSR1` for a full survey. Confirm the running executable with `readlink /proc/<pid>/exe` before using `kill -USR1 <pid>`. Remove the marker and restart the agent to revoke the permission.

## Optional Environment reports

Starting with v0.1.0-alpha.2, the paired agent can also report nearby Wi-Fi broadcasts heard during the same passive visits. This is **off by default**. Use both `-allow-survey -report-environment`, or create both `survey.enabled` and `environment.enabled` before restarting the paired agent with the current startup hook. Remove `environment.enabled` and restart the agent to stop sending these observations. The standalone `-survey` command sends nothing to UniFi.

This option shares visible network names, BSSIDs, channel, width and measured signal with the paired controller. It includes noise and signal-to-noise ratio when available. UniFi can retain this data. Check your site's privacy requirements first. UniFi can flag an unrecognized broadcast using one of your network names. Check the reporting device and the observed BSSID against your controller inventory.

The reader accepts only beacons received on the visited primary channel. It skips cached results, hidden names, the private mesh profile and invalid signal measurements. Each observation expires after 30 seconds and is sent at most once in a regular inform. The reader adds no extra channel visits. Short passive visits can miss beacons. The home channel uses continuous airtime measurements and is excluded from the visits. Check AirView's Environment view for recent observations attributed to this AP.

### Identify other APs at your site

By default the agent identifies known BSSIDs using `parents.json`. For sites with additional SSIDs, create a private `environment.json` beside `pairing.json`. Use the controller's current AP records. Include each visible 2.4 and 5 GHz broadcast's BSSID and exact SSID from `vap_table` and the owning AP's device MAC. This synthetic example shows two broadcasts on the same AP.

```json
[
  {"bssid":"02:00:00:00:01:02","device":"02:00:00:00:01:01","ssid":"Workshop"},
  {"bssid":"02:00:00:00:01:04","device":"02:00:00:00:01:01","ssid":"Guest"}
]
```

With this file present, Environment reports use only its exact BSSID and SSID matches to identify site APs. Other observations still go to the controller without a site identity. The file cannot authorize an uplink. It does not change how other APs identify the ASUS. Keep the file mode 0600, check the count with the paired `-check` command, then restart the agent when the inventory changes. A malformed inventory disables Environment reporting and leaves ordinary surveys running.

On Network 11, a second scan identified an additional SSID of a known AP after its exact entry was added. The previous warning stayed in the controller at its original timestamp. For the reverse direction, see [peer discovery](mesh.md#optional-peer-discovery). Check the observed BSSID against the active broadcast list before drawing conclusions. A name match alone is insufficient.

## What happens on the radios

Each visit uses a 35 ms passive dwell on one driver-approved channel. Visits are spaced at least one second apart. No probes are sent. The home channel is already measured continuously. A survey checks the gateway, parent authorization, channels, client lists and both broadcasts before and after each visit. A change or missing fresh measurement stops the sweep. The agent requests a scan abort on timeout. A process lock keeps surveys and radio provisioning apart. The router can pause data briefly during each visit. A driver or kernel hang can still require local recovery.

The agent accepts authenticated `spectrum-scan`, `quick-scan` and `scan_band` requests. A quick scan selects a band. The driver supplies the legal channel list. Remote requests are limited to one every five minutes. A complete spectrum or quick scan publishes the radio tables before sending the completion event. Partial readings can appear without a completion event.

## Check for a partial sweep

A full-looking table can include old rows. Check both radio ages and the controller's completion time. On one live pass, 2.4 GHz refreshed while part of the 5 GHz table retained older readings. The next complete sweep refreshed both bands while the client remained associated. If a sweep stops, check the parent and gateway and wait for a quiet interval before requesting another one.

## Interpret the results

Use the Network application’s Airtime view or `stat/spectrum-scan/<device-mac>` under the site's classic API. Each measured 20 MHz channel contributes to the width tabs that the driver supports. Wider tabs group these samples by block center. They are derived from individual channel observations. One unit tested with 13 legal 2.4 GHz channels and 16 legal 5 GHz channels produced 26 and 42 width rows respectively. Permitted channels depend on the radio and regulatory domain.

Utilization and interference are percentages from short observations. The driver reports airtime, independent of how many nearby SSIDs were visible. It cannot provide a continuous FFT trace or identify the device producing non-Wi-Fi energy. Readings older than 24 hours and uninitialized samples are omitted. The age sent for a radio is the oldest included sample, measured against the driver clock. A scan on the current uplink does not create an independent backhaul.

See [the measured effect of stale readings](hardware.md#why-airview-can-look-empty) on channel counts and the limits of the spectrum diagnostic.

The [openUF protocol notes](https://github.com/yesrab/openUF/blob/21505ccca65862301915c084b91b7e8078691d45/PROTOCOL-VALIDATION.md) describe the table, units and completion event. The field layout follows Broadcom's [impl51 channel statistics](https://github.com/bl4ko/asuswrt-merlin-ac86u/blob/cb964e6e04eedbf728b812fad8ed266c43d22c48/release/src-rt-5.02hnd/bcmdrivers/broadcom/net/wl/impl51/main/src/include/wlioctl.h).
