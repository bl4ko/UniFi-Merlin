#include <assert.h>
#include <stdio.h>
#include <string.h>

static struct {
    const char *field;
    const char *value;
} fields[] = {
    {"productid", "RT-AC86U"}, {"sw_mode", "3"}, {"wlc_band", "1"},
    {"wl1_ifname", "eth6"}, {"wl1_mode", "wet"}, {"wl1_auth_mode_x", "psk2"},
    {"wl1_crypto", "aes"}, {"wl1.1_auth_mode_x", "psk2"}, {"wl1.1_crypto", "aes"},
    {"wl1_ssid", "vwire-0123456789abcdef"}, {"wl1_wpa_psk", "temporary"},
    {"wlc_ssid", "Home"}, {"wlc_wpa_psk", "ordinary"},
    {"wl1.1_ssid", "Home"}, {"wl1.1_wpa_psk", "ordinary"}
};
static char saved_key[65], saved_name[33];
static int writes, fail_at, ignore_at;

static const char **value(const char *field) {
    for (size_t i = 0; i < sizeof fields / sizeof fields[0]; i++)
        if (!strcmp(fields[i].field, field))
            return &fields[i].value;
    assert(0);
    return NULL;
}
static const char *nvram_safe_get(const char *field) { return *value(field); }
static int nvram_match(const char *field, const char *v) { return !strcmp(*value(field), v); }
static int nvram_set(const char *field, const char *v) {
    assert(!strcmp(field, "wl1_wpa_psk") || !strcmp(field, "wl1_ssid"));
    if (++writes == fail_at)
        return -1;
    if (writes != ignore_at)
        *value(field) = strcpy(!strcmp(field, "wl1_ssid") ? saved_name : saved_key, v);
    return 0;
}

#include "merlin-boot.h"

int main(void) {
    const char *mesh = *value("wl1_ssid");
    for (size_t i = 0; i < sizeof fields / sizeof fields[0]; i++) {
        const char *v = fields[i].value;
        if (!strcmp(fields[i].field, "wl1_wpa_psk"))
            continue;
        fields[i].value = "";
        assert(merlin_recover_uplink() <= 0 && !writes);
        fields[i].value = v;
    }
    *value("wl1_ssid") = "vwire-0123456789abcdeg";
    assert(merlin_recover_uplink() == 0 && !writes);
    *value("wl1_ssid") = mesh;
    *value("wl1.1_wpa_psk") = "mismatch";
    assert(merlin_recover_uplink() == -1 && !writes);
    *value("wl1.1_wpa_psk") = "ordinary";
    for (int i = 1; i <= 2; i++) {
        for (int ignore = 0; ignore <= 1; ignore++) {
            *value("wl1_wpa_psk") = "temporary";
            fail_at = ignore ? 0 : i;
            ignore_at = ignore ? i : 0;
            writes = 0;
            assert(merlin_recover_uplink() == -1 && writes == i);
            assert(nvram_match("wl1_ssid", mesh));
        }
    }
    fail_at = ignore_at = writes = 0;
    *value("wl1_wpa_psk") = "temporary";
    assert(merlin_recover_uplink() == 1 && writes == 2);
    assert(nvram_match("wl1_ssid", "Home") && nvram_match("wl1_wpa_psk", "ordinary"));
    assert(merlin_recover_uplink() == 0 && writes == 2);
    *value("wl1_ssid") = mesh;
    assert(merlin_recover_uplink() == 1 && writes == 3);
    puts("Boot recovery checks passed");
    return 0;
}
