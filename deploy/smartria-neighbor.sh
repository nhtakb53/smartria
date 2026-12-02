#!/bin/sh
# smartria-neighbor: Matter 컨트롤러(Nest Hub 등)와의 IPv6 이웃 탐색을 대신 해 준다.
#
# 이 집의 KT 공유기(GiGA WiFi home)는 IPv6 멀티캐스트를 넘기지 않고 유니캐스트는 넘긴다
# (2026-12-02 확인, docs/research/08-home-network.md). 그래서 Jetson과 Nest Hub가 서로의
# MAC을 찾지 못해(이웃 탐색 실패) Google Home에서 기기가 오프라인으로 보였다.
#
# 이 스크립트는 IPv4 mDNS(이건 통한다)로 브리지와 같은 Matter 패브릭의 다른 노드를 찾아
# MAC과 링크 로컬 주소를 이웃 표에 직접 넣고, 주기적으로 ping해 양쪽 이웃 표를 유지한다.
# 상대는 우리 ping 앞의 이웃 확인(유니캐스트)을 받으며 우리 MAC을 배운다.
#
# root로 돈다(ip neigh replace). 설치와 해제는 docs/home-setup.md.
# 환경 변수: IFACE(기본 eth0), INTERVAL(ping 간격, 기본 15초), REFRESH(다시 찾는 간격, 기본 300초)
set -u
IFACE=${IFACE:-eth0}
INTERVAL=${INTERVAL:-15}
REFRESH=${REFRESH:-300}
peers=""  # "링크로컬 MAC" 줄 목록
last=0
warned=0

discover() {
	me=$(ip -4 -o addr show dev "$IFACE" | awk '{split($4, a, "/"); print a[1]; exit}')
	[ -n "$me" ] || return
	# avahi-browse -p: =;iface;proto;name;type;domain;host;address;port;txt
	list=$(timeout 10 avahi-browse -rpt _matter._tcp 2>/dev/null |
		awk -F';' -v i="$IFACE" '$1 == "=" && $2 == i && $3 == "IPv4" {print $4, $7, $8}' | sort -u)
	# 운영 인스턴스 이름은 "패브릭ID(16자)-노드ID". 우리 브리지가 든 패브릭만 본다.
	fabrics=$(printf '%s\n' "$list" | awk -v me="$me" '$3 == me {print substr($1, 1, 16)}' | sort -u)
	found=""
	for f in $fabrics; do
		for pair in $(printf '%s\n' "$list" | awk -v f="$f" -v me="$me" 'substr($1, 1, 16) == f && $3 != me {print $2 "," $3}' | sort -u); do
			host=${pair%,*}
			v4=${pair#*,}
			ll=$(timeout 5 avahi-resolve -6 -n "$host" 2>/dev/null | awk '$2 ~ /^fe80:/ {print $2; exit}')
			ping -c 1 -W 2 "$v4" >/dev/null 2>&1 # IPv4 ARP로 MAC을 얻는다
			mac=$(ip neigh show "$v4" dev "$IFACE" | awk '/lladdr/ {print $3; exit}')
			if [ -n "$ll" ] && [ -n "$mac" ]; then
				found="$found$ll $mac
"
			fi
		done
	done
	if [ -z "$found" ]; then
		# 부팅 직후에는 브리지가 아직 광고하지 않아 우리 패브릭을 모른다. 찾을 때까지 매번 다시 찾는다.
		if [ -z "$peers" ] && [ "$warned" = 0 ]; then
			echo "컨트롤러를 아직 찾지 못함. 찾을 때까지 ${INTERVAL}초마다 다시 찾는다"
			warned=1
		fi
		return # 못 찾으면 이전 목록을 유지한다
	fi
	warned=0
	if [ "$found" != "$peers" ]; then
		echo "컨트롤러: $(printf '%s' "$found" | tr '\n' ';')"
		peers=$found
	fi
}

while :; do
	now=$(date +%s)
	if [ -z "$peers" ] || [ $((now - last)) -ge "$REFRESH" ]; then
		discover
		last=$now
	fi
	printf '%s' "$peers" | while read -r ll mac; do
		[ -n "$ll" ] || continue
		ip -6 neigh show "$ll" dev "$IFACE" | grep -q lladdr ||
			ip -6 neigh replace "$ll" lladdr "$mac" dev "$IFACE" nud stale
		ping -6 -c 1 -W 2 -I "$IFACE" "$ll" >/dev/null 2>&1
	done
	sleep "$INTERVAL"
done
