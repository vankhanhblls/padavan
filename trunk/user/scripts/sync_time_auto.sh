#!/bin/sh
# Auto Time Sync for Padavan (NTP -> HTTP Date -> 3G/4G/5G SIM NITZ without Data -> Modem Gateway)
# Support: Van Khanh | Tel/Zalo: 0325456250 | Email: admin@vankhanh2001.io.vn

LOCK_FILE="/tmp/sync_time_auto.lock"

if [ -f "$LOCK_FILE" ]; then
	OLD_PID=$(cat "$LOCK_FILE" 2>/dev/null)
	if [ -n "$OLD_PID" ] && kill -0 "$OLD_PID" 2>/dev/null; then
		exit 0
	fi
fi
echo $$ > "$LOCK_FILE"
trap 'rm -f "$LOCK_FILE"' EXIT INT TERM

if [ -x /usr/bin/vkproxy-ctl ]; then
	/usr/bin/vkproxy-ctl sync-time && exit 0
fi

# Fallback NTP if vkproxy-ctl is unavailable
for srv in vn.pool.ntp.org time.google.com time.cloudflare.com pool.ntp.org; do
	if /usr/sbin/ntpd -q -n -p "$srv" >/dev/null 2>&1; then
		nvram set ntpc_counter=1 >/dev/null 2>&1
		logger -t "AutoTime" "Synced time via NTP ($srv): $(date)"
		exit 0
	fi
done

exit 1
