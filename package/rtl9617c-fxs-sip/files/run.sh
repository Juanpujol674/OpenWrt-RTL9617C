#!/bin/sh
set -eu
umask 077
base=/usr/libexec/tyvoice
ns=tyvoice_46
[ "$(id -u)" = 0 ] && [ -x "$base/tyvoice" ] || exit 1
mode=${1:-}
case "$mode" in
	local) exec timeout -k 8 210 "$base/tyvoice" local ;;
	service|ims) ;;
	*) echo 'Usage: tyvoice-test local|ims'; exit 2 ;;
esac

state() {
	echo "$1"
	if [ "$mode" = service ]; then echo "$1" > /var/run/tyvoice.state; fi
}

cleanup() {
	for pid in "$client" "$dhcp"; do
		[ -n "$pid" ] || continue
		kill -TERM "$pid" 2>/dev/null || :
		wait "$pid" 2>/dev/null || :
	done
	client= dhcp=
	if [ "$owned" = 1 ]; then
		ip netns del "$ns" || :
		owned=0
	fi
}

# Keep the lease renewed. Never change the default namespace's WAN or DNS.
setup() {
	ip netns add "$ns" || return 1
	owned=1
	ip link add link pon0 name pon0.46 type vlan id 46 || return 1
	ip link set pon0.46 netns "$ns" || { ip link del pon0.46; return 1; }
	ip -n "$ns" link set lo up || return 1
	ip -n "$ns" link set pon0.46 up || return 1
	ip netns exec "$ns" nft -f - <<'RULES' || return 1
table ip tyvoice {
 chain input {
  type filter hook input priority 0; policy drop;
  iifname "lo" accept
  udp sport 67 udp dport 68 accept
  udp dport 5060 ip saddr { 116.31.226.17, 116.31.226.1 } accept
  udp dport 5060 drop
  ct state established,related accept
 }
}
RULES
	ip netns exec "$ns" udhcpc -f -t 4 -T 3 -n -s "$base/dhcp.sh" -i pon0.46 </dev/null >/dev/null 2>&1 &
	dhcp=$!
	i=0
	while ! ip -n "$ns" route get 192.168.200.1 >/dev/null 2>&1; do
		i=$((i+1))
		if [ "$i" -gt 15 ] || ! kill -0 "$dhcp" 2>/dev/null; then state NO_DHCP; return 1; fi
		sleep 1
	done
	result=$(ip netns exec "$ns" timeout 8 nslookup -type=A bac01.sz.gd.ctcims.cn 192.168.200.1 </dev/null) || { state NO_DNS; return 1; }
	proxy=$(printf '%s\n' "$result" | awk '$1=="Address:" && $2=="116.31.226.1" {b=$2} $1=="Address:" && $2=="116.31.226.17" {a=$2} END {print (b ? b : a)}')
	[ -n "$proxy" ] || { state UNCONFIRMED_PROXY; return 1; }
}

owned=0 client= dhcp=
trap cleanup EXIT
trap 'cleanup; state STOPPED; exit 0' INT HUP TERM
while :; do
	if [ "$(uci -q get rtl9617c_h248.main.enabled || :)" = 1 ]; then state H248_ACTIVE; exit 1; fi
	if ip link show pon0.46 >/dev/null 2>&1; then state VLAN_ALREADY_IN_USE; exit 1; fi
	state STARTING
	if setup; then
		state NETWORK_READY
		if [ "$mode" = ims ]; then
			ip netns exec "$ns" timeout -k 12 900 "$base/tyvoice" ims "$proxy"
			exit 0
		fi
		ip netns exec "$ns" "$base/tyvoice" service "$proxy" </dev/null &
		client=$!
		rc=0
		wait "$client" || rc=$?
		client=
		# Only retry a network failure. Stop on rejected credentials or bad settings.
		[ "$rc" = 75 ] || exit "$rc"
	else
		[ "$mode" = service ] || exit 1
	fi
	cleanup
	state RECONNECTING
	sleep 30 &
	client=$!
	wait "$client"
	client=
done
