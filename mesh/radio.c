#include <arpa/inet.h>
#include <errno.h>
#include <linux/if_ether.h>
#include <linux/if_packet.h>
#include <linux/sockios.h>
#include <net/if.h>
#include <poll.h>
#include <stdbool.h>
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <sys/ioctl.h>
#include <sys/socket.h>
#include <time.h>
#include <unistd.h>

/* impl51 wl_ioctl_t with the zero selector for radio commands. */
struct wl_ioctl {
    unsigned cmd;
    void *buf;
    unsigned len;
    uint8_t set;
    unsigned used, needed, driver;
};
_Static_assert(sizeof(struct wl_ioctl) == 40, "expected aarch64 ABI");

static int driver(int fd, unsigned cmd, const char *name, const void *value, size_t len) {
    unsigned char data[256] = {0};
    size_t off = name ? strlen(name) + 1 : 0;
    if (off + len > sizeof data)
        return 1;
    if (name)
        memcpy(data, name, off);
    memcpy(data + off, value, len);
    struct wl_ioctl req = {.cmd = cmd, .buf = data, .len = off + len, .set = true, .driver = 0};
    struct ifreq r = {.ifr_name = "eth6"};
    r.ifr_data = (void *)&req;
    if (ioctl(fd, SIOCDEVPRIVATE, &r) < 0) {
        perror(name ? name : "join");
        return 1;
    }
    return 0;
}
/* RFC 5227 probes on the unnumbered VLAN. Require a reply to the caller's test MAC. */
static int test_arp(const char *nic, const unsigned char *expected, const char *gw) {
    unsigned char pkt[60] = {0};
    int fd = socket(AF_PACKET, SOCK_RAW, htons(ETH_P_ARP));
    if (fd < 0)
        return 1;
    struct sockaddr_ll addr = {.sll_family = AF_PACKET,
                               .sll_protocol = htons(ETH_P_ARP),
                               .sll_ifindex = if_nametoindex(nic),
                               .sll_halen = 6};
    struct ifreq dev = {0};
    if (strlen(nic) >= sizeof dev.ifr_name)
        return 1;
    strcpy(dev.ifr_name, nic);
    if (ioctl(fd, SIOCGIFHWADDR, &dev) < 0 || memcmp(dev.ifr_hwaddr.sa_data, expected, 6))
        return 1;
    if (addr.sll_ifindex == 0 || bind(fd, (struct sockaddr *)&addr, sizeof addr) < 0)
        return 1;
    memset(addr.sll_addr, 255, 6);
    memset(pkt, 255, 6);
    memcpy(pkt + 6, expected, 6);
    pkt[12] = 8;
    pkt[13] = 6;
    pkt[15] = 1;
    pkt[16] = 8;
    pkt[18] = 6;
    pkt[19] = 4;
    pkt[21] = 1;
    memcpy(pkt + 22, expected, 6);
    if (inet_pton(AF_INET, gw, pkt + 38) != 1)
        return 1;
    unsigned matched = 0;
    for (int n = 0; n < 3; n++) {
        if (sendto(fd, pkt, sizeof pkt, 0, (void *)&addr, sizeof addr) != (ssize_t)sizeof pkt) {
            perror("ARP");
            return 1;
        }
        struct pollfd poller = {fd, POLLIN, 0};
        struct timespec sent, now;
        if (clock_gettime(CLOCK_MONOTONIC, &sent))
            return 1;
        for (;;) {
            if (clock_gettime(CLOCK_MONOTONIC, &now))
                return 1;
            long left =
                900 - (now.tv_sec - sent.tv_sec) * 1000 - (now.tv_nsec - sent.tv_nsec) / 1000000;
            if (left <= 0)
                break;
            int rc = poll(&poller, 1, (int)left);
            if (rc < 0)
                return 1;
            if (!rc)
                break;
            unsigned char resp[64];
            ssize_t len = recv(fd, resp, sizeof resp, 0);
            if (len >= 42 && resp[12] == 8 && resp[13] == 6 && resp[21] == 2 &&
                !memcmp(resp, expected, 6) && !memcmp(resp + 32, expected, 6) &&
                !memcmp(resp + 28, pkt + 38, 4)) {
                matched++;
                break;
            }
        }
        usleep(100000);
    }
    printf("test frame replies: %u/3\n", matched);
    close(fd);
    return matched == 3 ? 0 : 1;
}

int main(int argc, char **argv) {
    alarm(5);
    if (argc < 2 || access("armed", F_OK) != 0 || access("/sys/class/net/eth6", F_OK) ||
        access("/sys/class/net/eth6/brport", F_OK) == 0 || errno != ENOENT)
        return 2;
    int fd = socket(AF_INET, SOCK_DGRAM, 0);
    if (fd < 0)
        return 3;
    uint8_t mac[6];
    if (argc < 3 ||
        sscanf(argv[2], "%hhx:%hhx:%hhx:%hhx:%hhx:%hhx", &mac[0], &mac[1], &mac[2], &mac[3],
               &mac[4], &mac[5]) != 6 ||
        mac[0] & 1)
        return 2;
    if (!strcmp(argv[1], "join")) {
        char ssid[36] = {0};
        if (!fgets(ssid, sizeof ssid, stdin))
            return 2;
        uint32_t n = strcspn(ssid, "\r\n");
        if (n != 22 || strncmp(ssid, "vwire-", 6))
            return 2;
        /* wl_join_params_t with a single 5 GHz primary chanspec. */
        uint8_t buf[50] = {0};
        memcpy(buf, &n, 4);
        memcpy(buf + 4, ssid, n);
        memcpy(buf + 36, mac, 6);
        buf[44] = 1;
        if (argc != 4)
            return 2;
        char *end = NULL;
        long channel = strtol(argv[3], &end, 10);
        if (!end || *end || channel < 36 || channel > 177)
            return 2;
        buf[48] = (uint8_t)channel;
        buf[49] = 0xd0;
        return driver(fd, 26, NULL, buf, sizeof buf);
    }
    if (!strcmp(argv[1], "four") || !strcmp(argv[1], "three")) {
        uint8_t buf[16] = {0};
        buf[0] = !strcmp(argv[1], "four");
        buf[4] = 1;
        memcpy(buf + 8, mac, 6);
        return driver(fd, 263, "dwds_config", buf, sizeof buf);
    }
    if (!strcmp(argv[1], "arp") && argc == 4 && (mac[0] & 3) == 2 &&
        access("/sys/class/net/umesh-test/brport", F_OK) != 0) {
        close(fd);
        return test_arp("umesh-test", mac, argv[3]);
    }
    return 2;
}
