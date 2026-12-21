#include <string.h>

/* Another firmware service may have saved the temporary mesh station profile. */
static int merlin_recover_uplink(void)
{
    char ssid[33], key[65];
    const char *selected = nvram_safe_get("wl1_ssid");
    const char *fallback, *psk;
    size_t n;

    if (!nvram_match("productid", "RT-AC86U") || !nvram_match("sw_mode", "3") ||
        !nvram_match("wlc_band", "1") || !nvram_match("wl1_ifname", "eth6") ||
        !nvram_match("wl1_mode", "wet") || !nvram_match("wl1_auth_mode_x", "psk2") ||
        !nvram_match("wl1_crypto", "aes") || !nvram_match("wl1.1_auth_mode_x", "psk2") ||
        !nvram_match("wl1.1_crypto", "aes"))
        return 0;
    if (strlen(selected) != 22 || strncmp(selected, "vwire-", 6) ||
        strspn(selected + 6, "0123456789abcdefABCDEF") != 16)
        return 0;

    fallback = nvram_safe_get("wlc_ssid");
    if (!*fallback || strlen(fallback) >= sizeof ssid || !strncmp(fallback, "vwire-", 6))
        return -1;
    strcpy(ssid, fallback);
    psk = nvram_safe_get("wlc_wpa_psk");
    n = strlen(psk);
    if (n < 8 || n >= sizeof key ||
        (n == 64 && strspn(psk, "0123456789abcdefABCDEF") != 64))
        return -1;
    strcpy(key, psk);
    if (!nvram_match("wl1.1_ssid", ssid) || !nvram_match("wl1.1_wpa_psk", key))
        return -1;

    if (!nvram_match("wl1_wpa_psk", key) &&
        (nvram_set("wl1_wpa_psk", key) || !nvram_match("wl1_wpa_psk", key)))
        return -1;
    return nvram_set("wl1_ssid", ssid) || !nvram_match("wl1_ssid", ssid) ? -1 : 1;
}
