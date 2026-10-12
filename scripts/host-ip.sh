#!/bin/sh
# Print the host's LAN IPv4 (the address of the default-route interface).
# Used as the dnsmasq answer for *.kbot.app.home.lab. Override with HOST_IP.
set -eu

if [ -n "${HOST_IP:-}" ]; then
  printf '%s\n' "$HOST_IP"
  exit 0
fi

case "$(uname -s)" in
  MINGW* | MSYS* | CYGWIN*)
    # Git Bash on Windows: take the best default route that is not link-local.
    ip=$(powershell.exe -NoProfile -NonInteractive -Command '
      $r = Get-NetRoute -DestinationPrefix "0.0.0.0/0" |
        Sort-Object { $_.RouteMetric + (Get-NetIPInterface -InterfaceIndex $_.InterfaceIndex -AddressFamily IPv4).InterfaceMetric }
      foreach ($x in $r) {
        $a = Get-NetIPAddress -InterfaceIndex $x.InterfaceIndex -AddressFamily IPv4 -ErrorAction SilentlyContinue |
          Where-Object { $_.IPAddress -notlike "169.254.*" } | Select-Object -First 1
        if ($a) { $a.IPAddress; break }
      }' | tr -d '\r')
    ;;
  Darwin)
    ip=$(ipconfig getifaddr "$(route -n get default 2>/dev/null | awk '/interface:/{print $2}')")
    ;;
  *)
    ip=$(ip -4 route get 1.1.1.1 2>/dev/null | sed -n 's/.* src \([0-9.]*\).*/\1/p')
    ;;
esac

case "${ip:-}" in
  '' | 127.* | 169.254.*)
    echo "host-ip: cannot determine LAN IPv4; set HOST_IP explicitly" >&2
    exit 1
    ;;
esac
printf '%s\n' "$ip"
