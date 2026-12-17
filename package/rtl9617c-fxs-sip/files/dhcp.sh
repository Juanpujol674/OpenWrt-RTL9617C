#!/bin/sh
set -eu
[ "$interface" = tyv0 ] && [ "$(ip netns identify $$)" = tyvoice ] || exit 1
# The hook runs only inside our private namespace. Never touch resolv.conf.
case "$1" in
	deconfig) ip -4 addr flush dev "$interface"; exit 0 ;;
	bound|renew) ;;
	*) exit 0 ;;
esac
case "${mask:-}" in ''|*[!0-9]*) exit 1 ;; esac
resolver=${dns:-}
resolver=${resolver%% *}
if [ "$mask" -lt 1 ] || [ "$mask" -gt 32 ] || [ -z "${router:-}" ]; then
	ip -4 addr flush dev "$interface"
	exit 1
fi
if [ "${TYVOICE_PRESET:-}" = sz ] && { [ "$mask" != 20 ] || [ "$resolver" != 192.168.200.1 ]; }; then
	ip -4 addr flush dev "$interface"
	exit 1
fi
printf '%s\n' "$resolver" > /var/run/tyvoice/dns
gw=${router%% *}
if ! ip -4 -o addr show dev "$interface" | grep -Fq " $ip/$mask "; then
	ip -4 addr flush dev "$interface"
	ip addr add "$ip/$mask" dev "$interface"
fi
ip route replace default via "$gw" dev "$interface"
