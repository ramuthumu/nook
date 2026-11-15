#!/bin/sh
set -eu
# Fail closed: no user session is offered until both protocol families are set up.
rm -f /run/agent-vm-ready
mode=${AGENT_VM_LAN:-blocked}
if [ -f /etc/nook-network ]; then mode=$(cat /etc/nook-network); fi
case "$mode" in lan|blocked|lan-only) ;; *) echo 'Invalid Nook network policy' >&2; exit 1 ;; esac
for firewall in iptables ip6tables; do
    "$firewall" -P OUTPUT DROP
    "$firewall" -F OUTPUT
    "$firewall" -A OUTPUT -o lo -j ACCEPT
done

# In LAN-only mode DNS must obey the same private-address restrictions.
if [ "$mode" != lan-only ]; then
awk '$1 == "nameserver" {print $2}' /etc/resolv.conf | while read -r resolver; do
    case "$resolver" in *:*) firewall=ip6tables ;; *) firewall=iptables ;; esac
    "$firewall" -A OUTPUT -d "$resolver" -p udp --dport 53 -j ACCEPT
    "$firewall" -A OUTPUT -d "$resolver" -p tcp --dport 53 -j ACCEPT
done
fi

if [ "$mode" = lan-only ]; then
    for subnet in 10.0.0.0/8 172.16.0.0/12 192.168.0.0/16; do
        iptables -A OUTPUT -d "$subnet" -j ACCEPT
    done
    for subnet in fc00::/7 fe80::/10 ff02::/16; do
        ip6tables -A OUTPUT -d "$subnet" -j ACCEPT
    done
    iptables -A OUTPUT -j REJECT
    ip6tables -A OUTPUT -j REJECT
elif [ "$mode" = blocked ]; then
    # Allow the Mac host secret-injecting proxy on the VM gateway before blocking RFC1918 LAN ranges.
    iptables -A OUTPUT -d 192.168.64.1 -p tcp --dport 47621 -j ACCEPT
    for subnet in 0.0.0.0/8 10.0.0.0/8 100.64.0.0/10 127.0.0.0/8 169.254.0.0/16 172.16.0.0/12 192.168.0.0/16 198.18.0.0/15 224.0.0.0/4 240.0.0.0/4; do
        iptables -A OUTPUT -d "$subnet" -j REJECT
    done
    # Only global IPv6 is eligible; block translation and tunnel ranges too.
    for subnet in 2001::/32 2002::/16 2001:db8::/32; do
        ip6tables -A OUTPUT -d "$subnet" -j REJECT
    done
    ip6tables -A OUTPUT -d 2000::/3 -j ACCEPT
else
    ip6tables -A OUTPUT -j ACCEPT
fi
if [ "$mode" != lan-only ]; then iptables -A OUTPUT -j ACCEPT; fi
touch /run/agent-vm-ready
if [ "${1:-}" = --firewall-only ]; then exit 0; fi
exec setpriv --reuid=1000 --regid=1000 --init-groups --no-new-privs \
    --bounding-set=-all sleep infinity
