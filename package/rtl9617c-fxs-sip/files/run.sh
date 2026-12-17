#!/bin/sh
set -efu
umask 077
base=/usr/libexec/tyvoice
ns=tyvoice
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

# Only create a child device. Do not move a live OpenWrt interface.
setup() {
	ip netns add "$ns" || return 1
	owned=1
	mkdir -p /var/run/tyvoice || return 1
	: > /var/run/tyvoice/dns
	if [ "$link" = vlan ]; then
		ip link add link "$parent" name tyv0 type vlan id "$vlan" || return 1
	else
		ip link add link "$parent" name tyv0 type macvlan mode private || return 1
	fi
	ip link set tyv0 netns "$ns" || { ip link del tyv0; return 1; }
	ip -n "$ns" link set lo up || return 1
	ip netns exec "$ns" nft -f - <<RULES || return 1
table ip tyvoice {
 chain input {
  type filter hook input priority 0; policy drop;
  iifname "lo" accept
  udp sport 67 udp dport 68 accept
  udp dport $local_port drop
  ct state established,related accept
 }
}
RULES
	ip -n "$ns" link set tyv0 up || return 1
	if [ "$method" = static ]; then
		ip -n "$ns" addr add "$address" dev tyv0 || return 1
		ip -n "$ns" route add default via "$gateway" dev tyv0 || return 1
		return 0
	fi
	export TYVOICE_PRESET="$preset"
	ip netns exec "$ns" udhcpc -f -t 4 -T 3 -n -s "$base/dhcp.sh" -i tyv0 </dev/null >/dev/null 2>&1 &
	dhcp=$!
	i=0
	while ! ip -n "$ns" -4 route show default | grep -q '^default '; do
		i=$((i+1))
		if [ "$i" -gt 15 ] || ! kill -0 "$dhcp" 2>/dev/null; then state NO_DHCP; return 1; fi
		sleep 1
	done
}

owned=0 client= dhcp=
trap cleanup EXIT
trap 'cleanup; state STOPPED; exit 0' INT HUP TERM
while :; do
	if [ "$(uci -q get rtl9617c_h248.main.enabled || :)" = 1 ]; then state H248_ACTIVE; exit 1; fi
	plan=$("$base/tyvoice" plan "$mode") || { state "$plan"; exit 1; }
	set -- $plan
	[ "$#" = 9 ] || { state BAD_PROFILE; exit 1; }
	link=$1 parent=$2 vlan=$3 method=$4 address=$5 gateway=$6 local_port=$7 reconnect=$8 preset=$9
	if [ "$link" = vlan ] && ip link show "$parent.$vlan" >/dev/null 2>&1; then
		state VLAN_ALREADY_IN_USE; exit 1
	fi
	state STARTING
	if setup; then
		if [ "$mode" = ims ]; then
			ip netns exec "$ns" timeout -k 12 900 "$base/tyvoice" ims
			exit 0
		fi
		ip netns exec "$ns" "$base/tyvoice" service </dev/null &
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
	[ "$reconnect" = true ] || exit 1
	state RECONNECTING
	sleep 30 &
	client=$!
	wait "$client"
	client=
done
