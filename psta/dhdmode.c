#include <linux/sockios.h>
#include <net/if.h>
#include <signal.h>
#include <errno.h>
#include <stdbool.h>
#include <stdint.h>
#include <stdio.h>
#include <string.h>
#include <sys/ioctl.h>
#include <sys/socket.h>
#include <unistd.h>

/* RT-AC86U impl51 main/src/include/dhdioctl.h, 64-bit userspace. */
struct dhd_ioctl {
    unsigned cmd;
    void *buf;
    unsigned len;
    bool set;
    unsigned used, needed, driver;
};
_Static_assert(sizeof(struct dhd_ioctl) == 40, "expected aarch64 DHD ABI");

static int setting(int fd, const char *name, bool write_mode, uint32_t *value) {
    unsigned char buf[256] = {0};
    size_t n = strlen(name) + 1;
    if (n + sizeof *value > sizeof buf)
        return -1;
    memcpy(buf, name, n);
    if (write_mode)
        memcpy(buf + n, value, sizeof *value);
    struct dhd_ioctl req = {.cmd = write_mode ? 3 : 2,
                            .buf = buf,
                            .len = write_mode ? n + sizeof *value : sizeof buf,
                            .set = write_mode,
                            .driver = 0x00444944};
    struct ifreq r = {.ifr_name = "eth6"};
    r.ifr_data = (void *)&req;
    if (ioctl(fd, SIOCDEVPRIVATE, &r) < 0) {
        perror(name);
        return -1;
    }
    if (!write_mode)
        memcpy(value, buf, sizeof *value);
    return 0;
}

static int switch_mode(int fd, bool proxy, bool bridge) {
    uint32_t off = 0, on = bridge ? 0 : 1;
    int rc = setting(fd, proxy ? "wet" : "psta", true, &off);
    if (rc && proxy)
        return rc;
    return setting(fd, proxy ? "psta" : "wet", true, &on) | rc;
}

int main(int argc, char **argv) {
    /* Merlin 386 has no timeout applet. Keep the deadline across exec. */
    if (signal(SIGALRM, SIG_DFL) == SIG_ERR)
        return 1;
    alarm(5);
    if (argc >= 3 && !strcmp(argv[1], "wl")) {
        execv("/usr/sbin/wl", argv + 1);
        perror("wl");
        return 1;
    }
    if (argc != 2)
        return 2;
    if (!strcmp(argv[1], "version")) {
        execl("/usr/sbin/dhd", "dhd", "-i", "eth6", "version", (char *)NULL);
        perror("dhd");
        return 1;
    }
    bool proxy = !strcmp(argv[1], "trial");
    bool read_only = !strcmp(argv[1], "status");
    bool bridge = !strcmp(argv[1], "bridge");
    if (bridge && (access("armed", F_OK) || access("/sys/class/net/eth6", F_OK) || !access("/sys/class/net/eth6/brport", F_OK) || errno != ENOENT))
        return 2;
    if (!proxy && !read_only && !bridge && strcmp(argv[1], "restore"))
        return 2;
    int fd = socket(AF_INET, SOCK_DGRAM, 0);
    if (fd < 0) {
        perror("socket");
        return 1;
    }
    int rc = read_only ? 0 : switch_mode(fd, proxy, bridge);
    uint32_t wet, psta;
    if (setting(fd, "wet", false, &wet) || setting(fd, "psta", false, &psta)) {
        rc = 1;
    } else {
        printf("wet=%u psta=%u\n", wet, psta);
        if (!read_only && (wet != (!proxy && !bridge) || psta != proxy))
            rc = 1;
    }
    close(fd);
    return rc != 0;
}
