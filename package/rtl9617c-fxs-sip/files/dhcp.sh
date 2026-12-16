#!/bin/sh
set -eu
[ "$interface" = pon0.46 ] && [ "$(ip netns identify $$)" = tyvoice_46 ] || exit 1
# The hook runs only inside our private namespace. Never touch resolv.conf.
case "$1" in
	deconfig) ip -4 addr flush dev "$interface"; exit 0 ;;
	bound|renew) ;;
	*) exit 0 ;;
esac
if [ "$mask" != 20 ] || [ "${dns%% *}" != 192.168.200.1 ] || [ "${lease:-0}" -lt 960 ]; then
	ip -4 addr flush dev "$interface"
	exit 1
fi
gw=${router%% *}
if ! ip -4 -o addr show dev "$interface" | grep -Fq " $ip/$mask "; then
	ip -4 addr flush dev "$interface"
	ip addr add "$ip/$mask" dev "$interface"
fi
ip route replace default via "$gw" dev "$interface"
