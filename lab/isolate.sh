#!/bin/sh
set -eu
dev=$(ip -4 route show default | awk 'NR==1 {print $5}')
[ -n "$dev" ]
case "$1" in
  offline | pulls)
    systemd-run --quiet --unit=kubepact-deadline --on-active=75m /usr/bin/systemctl poweroff
    echo "$1" > /run/kubepact-network
    for tool in iptables ip6tables; do
      "$tool" -t mangle -N KP-OUT
      if [ "$tool" = iptables ]; then
        iptables -t mangle -A KP-OUT -p tcp --sport 22 -m conntrack --ctdir REPLY -j RETURN
        if [ "$1" = pulls ]; then
          for proto in udp tcp; do
            iptables -t mangle -A KP-OUT -p "$proto" --dport 53 -m owner --socket-exists -j RETURN
          done
          for cidr in 10.0.0.0/8 100.64.0.0/10 127.0.0.0/8 169.254.0.0/16 172.16.0.0/12 192.168.0.0/16 224.0.0.0/3; do
            iptables -t mangle -A KP-OUT -d "$cidr" -j DROP
          done
          iptables -t mangle -A KP-OUT -p tcp --dport 443 -m owner --uid-owner 0 -j RETURN
        fi
      fi
      "$tool" -t mangle -A KP-OUT -j DROP
      "$tool" -t mangle -I POSTROUTING 1 -o "$dev" -j KP-OUT
    done
    iptables -I INPUT 1 -i "$dev" -p tcp --dport 6443 -j DROP
    ;;
  check)
    [ "$(cat /run/kubepact-network)" = "$2" ]
    systemctl is-active --quiet kubepact-deadline.timer
    [ "$(stat -c %u:%a /etc/rancher/k3s/k3s.yaml)" = 0:600 ]
    test -s /var/lib/rancher/k3s/server/token
    grep -q '"write-kubeconfig-mode":"0600"' /etc/rancher/k3s/config.yaml
    if grep -q '"token"' /etc/rancher/k3s/config.yaml; then exit 1; fi
    iptables -C INPUT -i "$dev" -p tcp --dport 6443 -j DROP
    for tool in iptables ip6tables; do
      "$tool" -t mangle -C POSTROUTING -o "$dev" -j KP-OUT
      "$tool" -t mangle -C KP-OUT -j DROP
      if [ "$2" = offline ] || [ "$tool" = ip6tables ]; then
        count=1
        if [ "$tool" = iptables ]; then
          count=2
          iptables -t mangle -C KP-OUT -p tcp --sport 22 -m conntrack --ctdir REPLY -j RETURN
        fi
        [ "$("$tool" -t mangle -S KP-OUT | grep -c '^-A ')" = "$count" ]
      fi
    done
    ;;
  *) exit 1 ;;
esac
