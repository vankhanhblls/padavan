<!DOCTYPE html>
<html>
<head>
<title><#Web_Title#> - 4G/5G — Sóng, SMS &amp; Biểu đồ mạng</title>
<meta http-equiv="Content-Type" content="text/html; charset=utf-8">
<meta http-equiv="Pragma" content="no-cache">
<meta http-equiv="Expires" content="-1">

<link rel="shortcut icon" href="images/favicon.ico">
<link rel="icon" href="images/favicon.png">
<link rel="stylesheet" type="text/css" href="/bootstrap/css/bootstrap.min.css">
<link rel="stylesheet" type="text/css" href="/bootstrap/css/main.css">

<script type="text/javascript" src="/jquery.js"></script>
<script type="text/javascript" src="/bootstrap/js/bootstrap.min.js"></script>
<script type="text/javascript" src="/state.js"></script>
<script type="text/javascript" src="/general.js"></script>
<script type="text/javascript" src="/popup.js"></script>

<style>
.vk-badge { display: inline-block; padding: 2px 6px; border-radius: 3px; font-size: 11px; font-weight: bold; color: #fff; }
.vk-ok { background: #2e8b57; }
.vk-fail { background: #c0392b; }
.vk-proto { background: #2980b9; text-transform: uppercase; }
.vk-card { background: #f9fafb; border: 1px solid #ddd; border-radius: 4px; padding: 10px 12px; margin-bottom: 10px; }
.vk-toast { display:none; padding: 8px 12px; border-radius: 4px; margin-bottom: 10px; font-weight: bold; }
.vk-toast-ok { background: #dff0d8; color: #3c763d; border: 1px solid #d6e9c6; }
.vk-toast-err { background: #f2dede; color: #a94442; border: 1px solid #ebccd1; }
.vk-small { font-size: 11px; color: #666; }
.sig-wrap { display: inline-flex; align-items: flex-end; height: 26px; gap: 3px; vertical-align: middle; margin-right: 8px; }
.sig-bar { width: 6px; background: #d5dbdb; border-radius: 2px; }
.sig-bar.on-good { background: #27ae60; }
.sig-bar.on-mid { background: #f39c12; }
.sig-bar.on-low { background: #e74c3c; }
.vk-metric-grid { display: flex; flex-wrap: wrap; gap: 8px; margin-top: 8px; }
.vk-metric { background: #fff; border: 1px solid #e1e4e8; border-radius: 4px; padding: 6px 10px; min-width: 115px; flex: 1 1 115px; }
.vk-metric .lbl { font-size: 11px; color: #666; }
.vk-metric .val { font-size: 13px; font-weight: bold; color: #222; }
.vk-sms-item { background: #fff; border: 1px solid #e1e4e8; border-radius: 4px; padding: 8px 10px; margin-bottom: 6px; }
.vk-embed-body { background: #fff !important; padding: 6px !important; margin: 0 !important; }
</style>

<script>
var $j = jQuery.noConflict();
var isEmbed = (location.search.indexOf('embed=1') >= 0);
var trafficTimer = null;
var lastTraffic = {};
var trafficHistory = [];

function showToast(msg, isErr) {
	var el = $j('#vk_toast');
	el.removeClass('vk-toast-ok vk-toast-err').addClass(isErr ? 'vk-toast-err' : 'vk-toast-ok');
	el.text(msg).stop(true, true).fadeIn(150);
	clearTimeout(window._vkToastT);
	window._vkToastT = setTimeout(function(){ el.fadeOut(400); }, 5000);
}

function apiGet(action, extraQuery, cb) {
	var url = '/vkproxy.cgi?action=' + encodeURIComponent(action) + (extraQuery ? '&' + extraQuery : '') + '&_=' + (new Date().getTime());
	$j.ajax({
		url: url, type: 'GET', cache: false, dataType: 'json', timeout: 25000,
		success: function(res) { if (cb) cb(res); },
		error: function(xhr, status) { if (cb) cb({ ok: false, error: 'Lỗi kết nối API (' + status + ')' }); }
	});
}

function apiPost(payload, cb) {
	$j.ajax({
		url: '/vkproxy.cgi?_=' + (new Date().getTime()), type: 'POST', cache: false,
		contentType: 'application/json; charset=utf-8', data: JSON.stringify(payload), dataType: 'json', timeout: 36000,
		success: function(res) { if (cb) cb(res); },
		error: function(xhr, status) { if (cb) cb({ ok: false, error: 'Lỗi kết nối API (' + status + ')' }); }
	});
}

function escHtml(s) {
	if (s === null || s === undefined) return '';
	return String(s).replace(/&/g,'&amp;').replace(/</g,'&lt;').replace(/>/g,'&gt;').replace(/"/g,'&quot;');
}

function renderSignalBars(bars) {
	var cls = bars >= 4 ? 'on-good' : (bars >= 2 ? 'on-mid' : 'on-low');
	var heights = [7, 11, 15, 20, 25];
	var html = '<span class="sig-wrap" title="' + bars + '/5 vạch sóng">';
	for (var i = 0; i < 5; i++) {
		html += '<span class="sig-bar ' + (i < bars ? cls : '') + '" style="height:' + heights[i] + 'px;"></span>';
	}
	html += '</span>';
	return html;
}

function syncTimeNow() {
	showToast('Đang đồng bộ giờ từ Mạng / Sóng SIM 4G-5G...', false);
	apiGet('sync_time', '', function(res) {
		if (!res || !res.ok) {
			showToast((res && res.error) ? res.error : 'Đồng bộ giờ chưa thành công', true);
			return;
		}
		$j('#st_time').text(res.router_time || '');
		var srcTxt = res.source ? (' [' + res.source + ']') : '';
		showToast('Đã đồng bộ chuẩn giờ: ' + (res.router_time || '') + srcTxt, false);
	});
}

function loadModemStatus() {
	var selPort = $j('#modem_port_sel').val() || '';
	var q = selPort ? ('port=' + encodeURIComponent(selPort)) : '';
	apiGet('modem_status', q, function(res) {
		if (!res || !res.ok || !res.modem) return;
		var m = res.modem;
		if (res.router_time) $j('#st_time').text(res.router_time);

		var opts = '<option value="">Tự động phát hiện</option>';
		var ports = m.ports || [];
		for (var i = 0; i < ports.length; i++) {
			opts += '<option value="' + escHtml(ports[i]) + '"' + (m.port === ports[i] ? ' selected' : '') + '>' + escHtml(ports[i]) + '</option>';
		}
		$j('#modem_port_sel').html(opts);

		if (!m.connected) {
			$j('#modem_sig_box').html('<span class="vk-badge vk-fail">CHƯA KẾT NỐI MODEM 4G/5G</span> <span class="vk-small">' + escHtml(m.error || '') + '</span>');
			$j('#modem_metrics').empty();
			return;
		}
		$j('#modem_sig_box').html(
			renderSignalBars(m.signal_bars) +
			'<b>' + escHtml(m.operator || 'Chưa rõ nhà mạng') + '</b> ' +
			'<span class="vk-badge vk-ok">' + escHtml(m.net_type || '4G/5G') + '</span> ' +
			'<b>' + m.signal_percent + '%</b> (' + m.rssi + ' dBm | CSQ: ' + m.csq + ')' +
			' &nbsp;<span class="vk-small">Cổng: ' + escHtml(m.port) + '</span>'
		);

		var items = [
			['Thiết bị / Model', (m.manufacturer ? m.manufacturer + ' ' : '') + (m.model || '-')],
			['Trạng thái SIM', m.sim_status || '-'],
			['Băng tần (Band)', m.band || '-'],
			['RSRP / RSRQ', (m.rsrp || '-') + ' / ' + (m.rsrq || '-')],
			['SINR / Cell ID', (m.sinr || '-') + ' / ' + (m.cell_id || '-')],
			['IMEI', m.imei || '-'],
			['Nhiệt độ', m.temp_c || '-'],
			['Giờ từ SIM (NITZ)', m.modem_time || '-']
		];
		var mh = '';
		for (var k = 0; k < items.length; k++) {
			mh += '<div class="vk-metric"><div class="lbl">' + items[k][0] + '</div><div class="val">' + escHtml(items[k][1]) + '</div></div>';
		}
		$j('#modem_metrics').html(mh);
	});
}

function loadSMS() {
	var selPort = $j('#modem_port_sel').val() || '';
	$j('#sms_list_box').html('<div class="vk-small">Đang đọc tin nhắn SMS từ SIM...</div>');
	apiPost({ action: 'sms_list', port: selPort }, function(res) {
		if (!res || !res.ok) {
			$j('#sms_list_box').html('<div class="vk-small" style="color:#c0392b;">' + escHtml((res && res.error) ? res.error : 'Không đọc được SMS') + '</div>');
			return;
		}
		var msgs = res.messages || [];
		if (!msgs.length) {
			$j('#sms_list_box').html('<div class="vk-small">Hộp thư đến trống (không có SMS trong SIM).</div>');
			return;
		}
		var html = '';
		for (var i = 0; i < msgs.length; i++) {
			var s = msgs[i];
			var idxs = JSON.stringify(s.indices || [s.index]);
			var stg = s.storage || '';
			var stgBadge = stg ? (' <span class="vk-small">[' + escHtml(stg) + ']</span>') : '';
			html += '<div class="vk-sms-item">' +
				'<div style="display:flex;justify-content:space-between;">' +
					'<span><b>' + escHtml(s.sender || 'Không rõ') + '</b>' + (s.unread ? ' <span class="vk-badge vk-proto">MỚI</span>' : '') + stgBadge + '</span>' +
					'<span><span class="vk-small">' + escHtml(s.timestamp || '') + '</span> ' +
					'<button type="button" class="btn btn-mini btn-danger" onclick=\'deleteSMS(' + idxs + ',false,"' + escHtml(stg) + '")\'>Xóa</button></span>' +
				'</div>' +
				'<div style="margin-top:4px;white-space:pre-wrap;word-break:break-word;">' + escHtml(s.text) + '</div>' +
			'</div>';
		}
		$j('#sms_list_box').html(html);
	});
}

function sendSMSNow() {
	var num = $j('#sms_to').val().trim();
	var txt = $j('#sms_body').val().trim();
	var selPort = $j('#modem_port_sel').val() || '';
	if (!num || !txt) { showToast('Vui lòng nhập số nhận và nội dung SMS!', true); return; }
	showToast('Đang gửi SMS tới ' + num + '...', false);
	apiPost({ action: 'sms_send', port: selPort, sms_number: num, sms_text: txt }, function(res) {
		if (!res || !res.ok) { showToast((res && res.error) ? res.error : 'Gửi SMS thất bại', true); return; }
		$j('#sms_body').val('');
		showToast('Đã gửi SMS tới ' + num + ' thành công!', false);
	});
}

function deleteSMS(indices, all, storage) {
	if (all && !confirm('Xóa toàn bộ tin nhắn SMS trên SIM và Modem?')) return;
	var selPort = $j('#modem_port_sel').val() || '';
	apiPost({ action: 'sms_delete', port: selPort, sms_storage: storage || '', sms_indices: indices, delete_all: !!all }, function(res) {
		if (!res || !res.ok) { showToast((res && res.error) ? res.error : 'Xóa SMS lỗi', true); return; }
		showToast('Đã xóa SMS.', false);
		loadSMS();
	});
}

function runFixUSB() {
	$j('#btn_fix_usb').prop('disabled', true).text('Đang Fix USB...');
	$j('#fix_diag_box').show().val('Đang tắt xung đột usb-modeswitch, nạp driver WWAN (DW5821e/Quectel/Sierra/Fibocom/Foxconn), khôi phục cổng USB và khởi động lại WAN...');
	showToast('Đang chạy Fix USB 4G/5G...', false);
	apiPost({ action: 'fix_usb' }, function(res) {
		$j('#btn_fix_usb').prop('disabled', false).text('Fix USB 4G/5G');
		if (!res || !res.ok) {
			var errMsg = (res && res.error) ? res.error : 'Fix USB gặp lỗi';
			$j('#fix_diag_box').show().val((res && res.report) ? res.report : ('LỖI: ' + errMsg));
			showToast(errMsg, true);
			return;
		}
		$j('#fix_diag_box').show().val(res.report || 'Hoàn tất Fix USB!');
		showToast('Fix USB hoàn tất! Đang quét lại sóng modem...', false);
		setTimeout(loadModemStatus, 1500);
	});
}

function runFixSMS() {
	var selPort = $j('#modem_port_sel').val() || '';
	$j('#btn_fix_sms').prop('disabled', true).text('Đang Fix SMS...');
	$j('#fix_diag_box').show().val('Đang dò cổng AT chuẩn SMS, cấu hình bộ nhớ ME/SM/MT, bật CNMI & PDU Tiếng Việt cho mọi loại card...');
	showToast('Đang chạy Fix SMS cho card 4G/5G...', false);
	apiPost({ action: 'fix_sms', port: selPort }, function(res) {
		$j('#btn_fix_sms').prop('disabled', false).text('Fix SMS');
		if (!res || !res.ok) {
			var errMsg = (res && res.error) ? res.error : 'Fix SMS gặp lỗi';
			$j('#fix_diag_box').show().val((res && res.report) ? res.report : ('LỖI: ' + errMsg));
			showToast(errMsg, true);
			return;
		}
		$j('#fix_diag_box').show().val(res.report || 'Hoàn tất Fix SMS!');
		showToast('Fix SMS thành công! Đang tải lại hộp thư SMS...', false);
		loadModemStatus();
		loadSMS();
	});
}

function sendCustomAT() {
	var cmd = $j('#at_input').val().trim();
	var selPort = $j('#modem_port_sel').val() || '';
	if (!cmd) return;
	$j('#at_output').val('Đang gửi ' + cmd + '...');
	apiPost({ action: 'at_cmd', port: selPort, at_cmd: cmd }, function(res) {
		if (!res || !res.ok) { $j('#at_output').val('LỖI: ' + ((res && res.error) ? res.error : 'Thất bại')); return; }
		$j('#at_output').val(res.output || 'OK');
	});
}

function fmtSpeed(kbps) {
	if (kbps >= 1024) return (kbps / 1024).toFixed(2) + ' MB/s (' + ((kbps * 8) / 1024).toFixed(2) + ' Mbps)';
	return kbps.toFixed(1) + ' KB/s';
}

function fmtBytes(b) {
	if (b >= 1073741824) return (b / 1073741824).toFixed(2) + ' GB';
	if (b >= 1048576) return (b / 1048576).toFixed(2) + ' MB';
	return (b / 1024).toFixed(1) + ' KB';
}

function loadTrafficOnce() {
	apiGet('traffic', '', function(res) {
		if (!res || !res.ok || !res.interfaces) return;
		var ifaces = res.interfaces;
		var sel = $j('#traf_iface');
		var curIf = sel.val();
		if (sel.children().length !== ifaces.length) {
			var opts = '';
			for (var i = 0; i < ifaces.length; i++) {
				opts += '<option value="' + escHtml(ifaces[i].name) + '">' + escHtml(ifaces[i].label) + '</option>';
			}
			sel.html(opts);
			if (curIf) sel.val(curIf);
			curIf = sel.val();
		}
		var target = null;
		for (var i = 0; i < ifaces.length; i++) {
			if (ifaces[i].name === curIf) { target = ifaces[i]; break; }
		}
		if (!target && ifaces.length) target = ifaces[0];
		if (!target) return;

		var ts = res.timestamp_ms || (new Date().getTime());
		var prev = lastTraffic[target.name];
		var rxKB = 0, txKB = 0;
		if (prev && ts > prev.ts) {
			var dt = (ts - prev.ts) / 1000.0;
			if (target.rx_bytes >= prev.rx) rxKB = (target.rx_bytes - prev.rx) / 1024.0 / dt;
			if (target.tx_bytes >= prev.tx) txKB = (target.tx_bytes - prev.tx) / 1024.0 / dt;
		}
		lastTraffic[target.name] = { rx: target.rx_bytes, tx: target.tx_bytes, ts: ts };

		trafficHistory.push({ rx: rxKB, tx: txKB });
		if (trafficHistory.length > 45) trafficHistory.shift();

		$j('#traf_rx_now').text(fmtSpeed(rxKB));
		$j('#traf_tx_now').text(fmtSpeed(txKB));
		$j('#traf_rx_tot').text(fmtBytes(target.rx_bytes));
		$j('#traf_tx_tot').text(fmtBytes(target.tx_bytes));
		drawTrafficChart();
	});
}

function drawTrafficChart() {
	var c = document.getElementById('traf_canvas');
	if (!c || !c.getContext) return;
	var ctx = c.getContext('2d');
	var w = c.width, h = c.height;
	ctx.clearRect(0, 0, w, h);
	ctx.fillStyle = '#ffffff';
	ctx.fillRect(0, 0, w, h);

	var maxV = 64;
	for (var i = 0; i < trafficHistory.length; i++) {
		if (trafficHistory[i].rx > maxV) maxV = trafficHistory[i].rx;
		if (trafficHistory[i].tx > maxV) maxV = trafficHistory[i].tx;
	}
	maxV = maxV * 1.15;

	ctx.strokeStyle = '#eceff1';
	ctx.lineWidth = 1;
	ctx.fillStyle = '#888';
	ctx.font = '10px sans-serif';
	for (var g = 0; g <= 4; g++) {
		var y = h - 18 - ((h - 28) * g / 4);
		ctx.beginPath(); ctx.moveTo(45, y); ctx.lineTo(w - 8, y); ctx.stroke();
		var val = (maxV * g / 4);
		ctx.fillText(val >= 1024 ? (val/1024).toFixed(1) + 'M' : Math.round(val) + 'K', 4, y + 3);
	}

	var plotLine = function(key, color, fill) {
		if (trafficHistory.length < 2) return;
		var step = (w - 56) / 44;
		ctx.beginPath();
		for (var i = 0; i < trafficHistory.length; i++) {
			var x = 46 + i * step;
			var y = h - 18 - ((h - 28) * (trafficHistory[i][key] / maxV));
			if (i === 0) ctx.moveTo(x, y); else ctx.lineTo(x, y);
		}
		ctx.strokeStyle = color;
		ctx.lineWidth = 2;
		ctx.stroke();
		ctx.lineTo(46 + (trafficHistory.length - 1) * step, h - 18);
		ctx.lineTo(46, h - 18);
		ctx.closePath();
		ctx.fillStyle = fill;
		ctx.fill();
	};
	plotLine('rx', '#27ae60', 'rgba(39,174,96,0.14)');
	plotLine('tx', '#2980b9', 'rgba(41,128,185,0.14)');
}

function vkModemBoot() {
	try {
		if (isEmbed) {
			$j('body').addClass('vk-embed-body');
			$j('#vk_outer_header, #vk_outer_sidebar, #footer').hide();
			$j('#vk_main_col').removeClass('span9').addClass('span12');
			$j('#vk_expand_btn').show();
		} else {
			show_banner(0);
			show_menu(9, -1, 0);
			show_footer();
		}
	} catch(e) {}
	loadModemStatus();
	loadTrafficOnce();
	trafficTimer = setInterval(loadTrafficOnce, 2000);
}
</script>
</head>

<body onunLoad="return unload_body();">
<div class="wrapper">
	<div id="vk_outer_header" class="container-fluid" style="padding-right: 0px">
		<div class="row-fluid">
			<div class="span3"><center><div id="logo"></div></center></div>
			<div class="span9"><div id="TopBanner"></div></div>
		</div>
	</div>
	<div id="Loading" class="popup_bg"></div>
	<div id="tabMenu" style="display:none;"></div>

	<div class="container-fluid" style="padding:0;">
		<div class="row-fluid">
			<div id="vk_outer_sidebar" class="span3">
				<div class="well sidebar-nav side_nav" style="padding: 0px;">
					<ul id="mainMenu" class="clearfix"></ul>
					<ul class="clearfix"><li><div id="subMenu" class="accordion"></div></li></ul>
				</div>
			</div>

			<div id="vk_main_col" class="span9">
				<div class="box well grad_colour_dark_blue" style="margin-bottom:0;">
					<h2 class="box_head round_top" style="display:flex;justify-content:space-between;align-items:center;">
						<span>Mạng di động 4G/5G, SMS &amp; Lưu lượng</span>
						<span>
							<span id="st_time" style="font-size:11px;font-weight:normal;margin-right:6px;"></span>
							<button type="button" class="btn btn-mini" onclick="syncTimeNow()" style="margin-right:4px;">Đồng bộ giờ</button>
							<a id="vk_expand_btn" href="/vkmodem.asp" target="_top" class="btn btn-mini btn-info" style="display:none;margin-right:8px;">Mở toàn màn hình</a>
						</span>
					</h2>
					<div class="round_bottom" style="padding: 10px;">
						<div id="vk_toast" class="vk-toast"></div>

						<div class="vk-card">
							<div style="display:flex;justify-content:space-between;align-items:center;flex-wrap:wrap;gap:6px;">
								<div id="modem_sig_box"><span class="vk-small">Đang quét card 4G/5G USB...</span></div>
								<div>
									Cổng AT:
									<select id="modem_port_sel" style="width:130px;height:26px;margin:0 4px;" onchange="loadModemStatus()"></select>
									<button type="button" class="btn btn-mini btn-info" onclick="loadModemStatus()">Quét sóng</button>
									<button type="button" class="btn btn-mini btn-warning" id="btn_fix_usb" onclick="runFixUSB()" style="margin-left:4px;">Fix USB 4G/5G</button>
								</div>
							</div>
							<div id="modem_metrics" class="vk-metric-grid"></div>
							<textarea id="fix_diag_box" rows="6" style="display:none;width:98%;margin-top:8px;font-family:monospace;font-size:11px;background:#1e1e1e;color:#d4d4d4;padding:6px;" readonly></textarea>
						</div>

						<div class="vk-card">
							<div style="display:flex;justify-content:space-between;align-items:center;flex-wrap:wrap;margin-bottom:6px;">
								<b>Biểu đồ lưu lượng mạng thời gian thực</b>
								<div>
									Giao diện:
									<select id="traf_iface" style="width:190px;height:26px;margin:0;" onchange="trafficHistory=[];loadTrafficOnce()"></select>
								</div>
							</div>
							<div style="margin-bottom:6px;font-size:12px;">
								<span style="color:#27ae60;font-weight:bold;">▼ Tải xuống: <span id="traf_rx_now">0 KB/s</span></span>
								(Tổng: <span id="traf_rx_tot">0 KB</span>)
								&nbsp;&nbsp;|&nbsp;&nbsp;
								<span style="color:#2980b9;font-weight:bold;">▲ Tải lên: <span id="traf_tx_now">0 KB/s</span></span>
								(Tổng: <span id="traf_tx_tot">0 KB</span>)
							</div>
							<canvas id="traf_canvas" width="700" height="150" style="width:100%;height:150px;border:1px solid #ddd;border-radius:4px;"></canvas>
						</div>

						<div class="vk-card">
							<div style="display:flex;justify-content:space-between;align-items:center;margin-bottom:6px;flex-wrap:wrap;gap:6px;">
								<b>Quản lý tin nhắn SMS (Hỗ trợ Tiếng Việt có dấu &amp; mọi dòng card 4G/5G)</b>
								<div>
									<button type="button" class="btn btn-mini btn-warning" id="btn_fix_sms" onclick="runFixSMS()">Fix SMS</button>
									<button type="button" class="btn btn-mini btn-info" onclick="loadSMS()" style="margin-left:4px;">Đọc hộp thư SMS</button>
									<button type="button" class="btn btn-mini btn-danger" onclick="deleteSMS([], true, '')" style="margin-left:4px;">Xóa hết SMS</button>
								</div>
							</div>
							<div style="margin-bottom:8px;">
								<input type="text" id="sms_to" placeholder="Số nhận (VD: 191, 888, 999)" style="width:155px;margin-right:5px;">
								<input type="text" id="sms_body" placeholder="Nội dung SMS (VD: KTTK)" style="width:270px;margin-right:5px;">
								<button type="button" class="btn btn-small btn-success" onclick="sendSMSNow()">Gửi SMS</button>
							</div>
							<div id="sms_list_box"><span class="vk-small">Bấm "Đọc hộp thư SMS" để tải tin nhắn từ SIM 4G/5G.</span></div>
						</div>

						<div class="vk-card">
							<b>Lệnh kiểm tra nâng cao (AT):</b>
							<div style="margin-top:6px;">
								<input type="text" id="at_input" placeholder="VD: ATI hoặc AT+CFUN=1,1" style="width:360px;margin-right:6px;">
								<button type="button" class="btn btn-small btn-primary" onclick="sendCustomAT()">Gửi lệnh</button>
							</div>
							<textarea id="at_output" rows="3" style="width:98%;margin-top:6px;font-family:monospace;font-size:11px;" readonly></textarea>
						</div>
					</div>
				</div>
			</div>
		</div>
	</div>

	<div id="footer"></div>
</div>
<script>vkModemBoot();</script>
</body>
</html>
