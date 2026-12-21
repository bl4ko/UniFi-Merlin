# Direct proxy stations

Broadcom PSTA creates an upstream station for each downstream MAC. The wireless parent can see separate source addresses without a wired uplink or a tunnel. If [mesh](mesh.md) is active, disable it before trying PSTA. A proxy can remain associated without authorization even after other clients have passed traffic. Broadcasts still share airtime. The parent must accept additional associations.

**A trial interrupts the repeater.** Keep local recovery access. Automatic rollback cannot recover from a kernel hang or power failure. This feature is independent of controller radio management. A running, paired agent is required for the supplied shared boot hook.

## Compatibility

The script checks RT-AC86U, Merlin build family 386.14, wireless firmware 10.10.122.20 (r683106), DHD 1.363.45.84015 (r676423), a 5 GHz parent on eth6 and secure broadcasts on eth5 and wl1.1. The gateway from Merlin DHCP must answer pings. The C helper uses the impl51 64-bit DHD ioctl ABI. Do not remove these checks to try another model.

The `wl` utility and DHD host driver have independent WET and PSTA modes. Changing only the radio can leave MAC translation active. The script configures both layers in RAM. It pauses the existing recovery monitor during association and resumes it after ten seconds. NVRAM remains in the original repeater layout.

## Trial and enrollment

After [installation](install.md), check the driver from the installation directory. The expected initial state is `wet=1 psta=0`.

```sh
cd /jffs/merlin-unifi
sh trial.sh check
```

Create a **fresh** private working directory. If one already exists, inspect its state and confirm any previous trial and guard have finished before proceeding. Never delete an active guard's files.

```sh
umask 077
mkdir /tmp/psta-trial && cp -p trial.sh dhdmode /tmp/psta-trial/
```

After successful preparation, run `sh trial.sh start` for a test with unconditional restoration within five minutes. For deployment, use `sh trial.sh enroll` instead. Both detach and arm an independent rollback before changing the uplink. Enrollment expires within ten minutes without approval. Use `touch /tmp/psta-trial/stop` to end observation early.

After reconnecting, inspect `/tmp/psta-trial/trial.log` and `timer.log`. Verify all of the following before approving enrollment:

1. Run `sh /tmp/psta-trial/trial.sh health`. Verify both secure broadcasts and gateway connectivity.
2. Connect a real client and verify its MAC with `wl -i eth5 autho_sta_list` or `wl -i wl1.1 autho_sta_list`. Find its matching dynamic wl1 interface with `ip -br link show`. Check that interface's `autho_sta_list` for the parent's BSSID.
3. Confirm increasing unicast traffic in both directions and the original source MAC on the LAN. A DHCP lease alone cannot prove that the Ethernet source survived. Check handoffs with an actual client.

Only after verifying these checks, run `touch /tmp/psta-trial/approved`. The script needs an observed authorized proxy, three healthy samples, the running timer and an unchanged configuration digest. It creates `/tmp/psta-trial/active` and `/jffs/merlin-unifi/psta.enabled`. Never create the enable marker manually.

## Recovery

At boot the hook waits for a working Merlin uplink. Three healthy samples retain PSTA. The startup recovery deadline is 90 seconds after arming. After activation, three consecutive failed checks about 30 seconds apart disable PSTA and request a wireless restart. These checks cover driver state, radio security, parent authorization, recovery monitor and gateway. The guard also restores WET when the same authorized client has sent unicast traffic but lacks an authorized upstream proxy for three consecutive successful checks. A departing client clears its own failure history. Wireless status calls have a five-second process alarm to avoid blocking recovery on a stalled driver query. Upgrade `trial.sh` and `dhdmode` together. They cannot detect every client or application failure.

A healthy gateway can coexist with a stalled client proxy. Run the [paired check](install.md#2-pair-in-the-foreground) during client traffic and repeat it across several minutes. An upstream station reporting only `AUTHENTICATED ASSOCIATED` is missing `AUTHORIZED`. Check bidirectional unicast counters. Repeated short client associations and a zero-byte proxy are signs of a broken path even when the AP itself remains online.

Keep the private runtime directory while active. Run `sh /tmp/psta-trial/trial.sh disable` to restore WET. After Wi-Fi returns, run `sh /tmp/psta-trial/trial.sh verify`. If runtime files are unavailable, remove only `/jffs/merlin-unifi/psta.enabled` and restart the router to recover the unchanged Merlin configuration.
