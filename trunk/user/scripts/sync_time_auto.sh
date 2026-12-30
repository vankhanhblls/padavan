#!/bin/sh
# Auto Time Sync for Padavan (NTP -> HTTP Date -> 3G/4G SIM NITZ without Data)
# Support: Van Khanh | Tel/Zalo: 0325456250 | Email: admin@vankhanh2001.io.vn

TAG="AutoTime"
LOCK_FILE="/tmp/sync_time_auto.lock"

if [ -f "$LOCK_FILE" ]; then
	OLD_PID=$(cat "$LOCK_FILE" 2>/dev/null)
	if [ -n "$OLD_PID" ] && kill -0 "$OLD_PID" 2>/dev/null; then
		exit 0
	fi
fi
echo $$ > "$LOCK_FILE"
trap 'rm -f "$LOCK_FILE"' EXIT INT TERM

log_msg() {
	logger -t "$TAG" "$1"
}

sync_via_ntp() {
	NTP_S0=$(nvram get ntp_server0 2>/dev/null)
	NTP_S1=$(nvram get ntp_server1 2>/dev/null)
	for srv in $NTP_S0 $NTP_S1 vn.pool.ntp.org time.google.com time.cloudflare.com pool.ntp.org; do
		[ -z "$srv" ] && continue
		if /usr/sbin/ntpd -q -n -p "$srv" >/dev/null 2>&1; then
			nvram set ntpc_counter=1 >/dev/null 2>&1
			log_msg "Synced time via NTP ($srv): $(date)"
			return 0
		fi
	done
	return 1
}

month_to_num() {
	case "$1" in
		Jan) echo "01" ;;
		Feb) echo "02" ;;
		Mar) echo "03" ;;
		Apr) echo "04" ;;
		May) echo "05" ;;
		Jun) echo "06" ;;
		Jul) echo "07" ;;
		Aug) echo "08" ;;
		Sep) echo "09" ;;
		Oct) echo "10" ;;
		Nov) echo "11" ;;
		Dec) echo "12" ;;
		*)   echo "" ;;
	esac
}

sync_via_http() {
	command -v curl >/dev/null 2>&1 || return 1
	for url in "http://connectivitycheck.gstatic.com/generate_204" "http://captive.apple.com/" "http://1.1.1.1/"; do
		HDR_DATE=$(curl -sI --connect-timeout 4 --max-time 6 "$url" 2>/dev/null | grep -i "^Date:" | head -n 1 | tr -d '\r')
		[ -z "$HDR_DATE" ] && continue
		# Example: Date: Wed, 30 Dec 2026 02:30:15 GMT
		DAY=$(echo "$HDR_DATE" | awk '{print $3}')
		MON_STR=$(echo "$HDR_DATE" | awk '{print $4}')
		YEAR=$(echo "$HDR_DATE" | awk '{print $5}')
		HMS=$(echo "$HDR_DATE" | awk '{print $6}')
		MON=$(month_to_num "$MON_STR")
		if [ -n "$MON" ] && [ -n "$YEAR" ] && [ "$YEAR" -ge 2020 ] 2>/dev/null; then
			DAY=$(printf "%02d" "$DAY" 2>/dev/null || echo "$DAY")
			if date -u -s "${YEAR}-${MON}-${DAY} ${HMS}" >/dev/null 2>&1; then
				nvram set ntpc_counter=1 >/dev/null 2>&1
				log_msg "Synced time via HTTP ($url): $(date)"
				return 0
			fi
		fi
	done
	return 1
}

query_modem_cclk() {
	DEV="$1"
	[ -c "$DEV" ] || return 1

	# Try comgt if available, otherwise raw serial AT query
	OUT=""
	if command -v comgt >/dev/null 2>&1; then
		SCRIPT_TMP="/tmp/at_cclk.gcom"
		cat > "$SCRIPT_TMP" <<'GCOMEOF'
opengt
 set com 115200n81
 set comecho off
 set senddelay 0.02
 waitquiet 1 0.2
 send "AT+CTZU=1^m"
 waitfor 1 "OK","ERROR"
 send "AT+CCLK?^m"
 get 2 "^m" $s
 get 2 "^m" $s
 print $s
 exit 0
GCOMEOF
		OUT=$(comgt -d "$DEV" -s "$SCRIPT_TMP" 2>/dev/null)
		rm -f "$SCRIPT_TMP"
	fi

	if ! echo "$OUT" | grep -q "+CCLK:"; then
		stty -F "$DEV" 115200 raw -echo -echoe -echok 2>/dev/null || true
		printf "AT+CTZU=1\r\n" > "$DEV" 2>/dev/null
		sleep 1
		printf "AT+CCLK?\r\n" > "$DEV" 2>/dev/null
		OUT=$(timeout 2 cat "$DEV" 2>/dev/null | tr -d '\r' | grep "+CCLK:" | head -n 1)
	fi

	# Parse +CCLK: "26/12/30,09:30:15+28"
	RAW=$(echo "$OUT" | sed -n 's/.*+CCLK:[[:space:]]*"\([0-9][0-9]\/[0-9][0-9]\/[0-9][0-9],[0-9][0-9]:[0-9][0-9]:[0-9][0-9]\).*/\1/p' | head -n 1)
	[ -z "$RAW" ] && return 1

	YY=$(echo "$RAW" | cut -d'/' -f1)
	MM=$(echo "$RAW" | cut -d'/' -f2)
	DD=$(echo "$RAW" | cut -d'/' -f3 | cut -d',' -f1)
	HMS=$(echo "$RAW" | cut -d',' -f2)

	YEAR=$((2000 + ${YY#0}))
	if [ "$YEAR" -lt 2020 ] || [ "$YEAR" -gt 2099 ]; then
		return 1
	fi

	if date -s "${YEAR}-${MM}-${DD} ${HMS}" >/dev/null 2>&1; then
		nvram set ntpc_counter=1 >/dev/null 2>&1
		log_msg "Synced time via Cellular SIM NITZ ($DEV, no data needed): $(date)"
		return 0
	fi
	return 1
}

sync_via_sim_nitz() {
	for dev in /dev/ttyUSB0 /dev/ttyUSB1 /dev/ttyUSB2 /dev/ttyUSB3 /dev/ttyACM0 /dev/ttyACM1; do
		if [ -c "$dev" ]; then
			if query_modem_cclk "$dev"; then
				return 0
			fi
		fi
	done
	return 1
}

# 1. Try NTP (internet)
sync_via_ntp && exit 0

# 2. Try HTTP Date header (if UDP/123 blocked)
sync_via_http && exit 0

# 3. Try Cellular SIM NITZ time via USB 3G/4G/LTE modem (works without mobile data)
sync_via_sim_nitz && exit 0

log_msg "Time sync failed (no NTP, HTTP, or SIM NITZ modem available yet)."
exit 1
