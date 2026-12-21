#include <dlfcn.h>
#include <errno.h>
#include <stdio.h>
#include <string.h>
#include <unistd.h>

static char *(*get_value)(const char *);
static int (*set_value)(const char *, const char *);

static int same(const char *field, const char *expected) {
    const char *v = get_value(field);
    return v && !strcmp(v, expected);
}
static int read_value(const char *field, char *dst, size_t cap) {
    const char *v = get_value(field);
    if (!v || !*v || strlen(v) >= cap)
        return -1;
    strcpy(dst, v);
    return 0;
}
static int mesh_name(const char *network) {
    return strlen(network) == 22 && !strncmp(network, "vwire-", 6) &&
           strspn(network + 6, "0123456789abcdefABCDEF") == 16;
}

static int line(char *dst, size_t cap) {
    if (!fgets(dst, cap, stdin))
        return -1;
    size_t n = strcspn(dst, "\r\n");
    if (dst[n] != '\n')
        return -1;
    dst[n] = 0;
    for (size_t i = 0; i < n; ++i)
        if ((unsigned char)dst[i] < 32 || (unsigned char)dst[i] > 126)
            return -1;
    return 0;
}
int main(int argc, char **argv) {
    alarm(5);
    if (argc != 2)
        return 2;
    void *lib = dlopen("/lib/libnvram.so", RTLD_NOW | RTLD_LOCAL);
    if (!lib)
        return 3;
    get_value = dlsym(lib, "nvram_get");
    set_value = dlsym(lib, "nvram_set");
    if (!get_value || !set_value || !same("productid", "RT-AC86U") || !same("wl1_ifname", "eth6") ||
        !same("wlc_band", "1") || !same("wl1_mode", "wet") || !same("wl1_auth_mode_x", "psk2") ||
        !same("wl1_crypto", "aes"))
        return 4;
    char orig[34], secret[66];
    if (read_value("wlc_ssid", orig, sizeof orig) ||
        read_value("wlc_wpa_psk", secret, sizeof secret) || !same("wl1.1_ssid", orig) ||
        !same("wl1.1_wpa_psk", secret))
        return 5;
    if (!strcmp(argv[1], "restore")) {
        if (access("armed", F_OK))
            return 10;
        int rc = set_value("wl1_wpa_psk", secret);
        rc |= set_value("wl1_ssid", orig);
        return (rc || !same("wl1_ssid", orig) || !same("wl1_wpa_psk", secret)) ? 6 : 0;
    }
    /* psta_monitor checks the primary SSID on every pass. NAS keeps the session key in memory. */
    if (!strcmp(argv[1], "settle") || !strcmp(argv[1], "active")) {
        char current[34];
        if (access("armed", F_OK) || read_value("wl1_ssid", current, sizeof current) ||
            !mesh_name(current))
            return 10;
        if (!strcmp(argv[1], "settle") && set_value("wl1_wpa_psk", secret))
            return 11;
        return same("wl1_wpa_psk", secret) ? 0 : 11;
    }
    if (!same("wl1_ssid", orig) || !same("wl1_wpa_psk", secret))
        return 7;
    if (!strcmp(argv[1], "check")) {
        puts("Repeater profile matches both local copies");
        return 0;
    }
    if (strcmp(argv[1], "test") && strcmp(argv[1], "use"))
        return 2;
    char network[34], pass[66];
    if (line(network, sizeof network) || line(pass, sizeof pass) || fgetc(stdin) != EOF ||
        ferror(stdin))
        return 8;
    if (!mesh_name(network) || strlen(pass) < 8 || strlen(pass) > 63 ||
        strspn(pass, "*") == strlen(pass))
        return 9;
    if (!strcmp(argv[1], "test")) {
        puts("Mesh profile shape validated");
        return 0;
    }
    if (access("armed", F_OK) || access("/sys/class/net/eth6", F_OK) ||
        access("/sys/class/net/eth6/brport", F_OK) == 0 || errno != ENOENT)
        return 10;
    if (set_value("wl1_wpa_psk", pass) || set_value("wl1_ssid", network) ||
        !same("wl1_ssid", network) || !same("wl1_wpa_psk", pass))
        return 11;
    return 0;
}
