<!DOCTYPE html>
<html>
<head>
<title><#Web_Title#> - VPN / Proxy Pro &amp; 4G/5G</title>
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
.vk-tabs { margin-bottom: 10px; }
.vk-badge { display: inline-block; padding: 2px 6px; border-radius: 3px; font-size: 11px; font-weight: bold; color: #fff; }
.vk-ok { background: #2e8b57; }
.vk-fail { background: #c0392b; }
.vk-wait { background: #7f8c8d; }
.vk-proto { background: #2980b9; text-transform: uppercase; }
.vk-dot { display: inline-block; width: 8px; height: 8px; border-radius: 50%; margin-right: 4px; }
.vk-dot-on { background: #27ae60; }
.vk-dot-off { background: #95a5a6; }
.vk-card { background: #f9fafb; border: 1px solid #ddd; border-radius: 4px; padding: 10px 12px; margin-bottom: 10px; }
.vk-table th, .vk-table td { vertical-align: middle !important; font-size: 12px; padding: 5px 6px !important; }
.vk-select { width: 100%; max-width: 210px; margin-bottom: 0 !important; font-size: 12px; height: 26px; padding: 2px 4px; }
.vk-mode { width: 110px; margin-bottom: 0 !important; font-size: 12px; height: 26px; padding: 2px 4px; }
.vk-toast { display:none; padding: 8px 12px; border-radius: 4px; margin-bottom: 10px; font-weight: bold; }
.vk-toast-ok { background: #dff0d8; color: #3c763d; border: 1px solid #d6e9c6; }
.vk-toast-err { background: #f2dede; color: #a94442; border: 1px solid #ebccd1; }
.vk-log { width: 98%; height: 200px; font-family: monospace; font-size: 11px; background: #1e1e1e; color: #d4d4d4; padding: 8px; }
.vk-chk-col { text-align: center !important; white-space: nowrap; }
.vk-small { font-size: 11px; color: #666; }

/* Signal bars */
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
var vkData = null;
var isEmbed = (location.search.indexOf('embed=1') >= 0);
var pollTimer = null;
var retryCount = 0;
var trafficTimer = null;
var lastTraffic = {};
var trafficHistory = []; // [{rxKbps, txKbps}]
var currentTab = 'devices';

function showToast(msg, isErr) {
	var el = $j('#vk_toast');
	el.removeClass('vk-toast-ok vk-toast-err').addClass(isErr ? 'vk-toast-err' : 'vk-toast-ok');
	el.text(msg).stop(true, true).fadeIn(150);
	clearTimeout(window._vkToastT);
	window._vkToastT = setTimeout(function(){ el.fadeOut(400); }, 5000);
}

// Use GET for read-only actions (100% immune to split-packet POST issues on page reload!)
function apiGet(action, extraQuery, cb) {
	var url = '/vkproxy.cgi?action=' + encodeURIComponent(action) + (extraQuery ? '&' + extraQuery : '') + '&_=' + (new Date().getTime());
	$j.ajax({
		url: url,
		type: 'GET',
		cache: false,
		dataType: 'json',
		timeout: 25000,
		success: function(res) { if (cb) cb(res); },
		error: function(xhr, status) {
			if (cb) cb({ ok: false, error: 'Lỗi kết nối API (' + status + ')' });
		}
	});
}

function apiPost(payload, cb) {
	$j.ajax({
		url: '/vkproxy.cgi?_=' + (new Date().getTime()),
		type: 'POST',
		cache: false,
		contentType: 'application/json; charset=utf-8',
		data: JSON.stringify(payload),
		dataType: 'json',
		timeout: 36000,
		success: function(res) { if (cb) cb(res); },
		error: function(xhr, status) {
			if (cb) cb({ ok: false, error: 'Lỗi kết nối API (' + status + ')' });
		}
	});
}

function escHtml(s) {
	if (s === null || s === undefined) return '';
	return String(s).replace(/&/g,'&amp;').replace(/</g,'&lt;').replace(/>/g,'&gt;').replace(/"/g,'&quot;');
}

function switchTab(id, btn) {
	currentTab = id;
	try { sessionStorage.setItem('vk_tab', id); } catch(e) {}
	$j('.vk-pane').hide();
	$j('#pane_' + id).show();
	$j('#vk_nav li').removeClass('active');
	$j('#tab_li_' + id).addClass('active');

	clearInterval(trafficTimer);
	trafficTimer = null;

	if (id === 'logs') {
		loadLogs();
	} else if (id === 'modem') {
		loadModemStatus();
		loadTrafficOnce();
		trafficTimer = setInterval(loadTrafficOnce, 2000);
	}
}

function loadState(silent) {
	apiGet('state', '', function(res) {
		if (!res || !res.ok) {
			if (retryCount < 6) {
				retryCount++;
				setTimeout(function(){ loadState(true); }, 1000);
			}
			if (!silent) showToast((res && res.error) ? res.error : 'Đang kết nối lại tới VKProxy...', true);
			return;
		}
		retryCount = 0;
		vkData = res;
		renderAll();
		if (res.checking) {
			$j('#vk_check_status').text('Đang kiểm tra: ' + res.check_prog + ' / ' + res.check_total + ' node...').show();
			clearTimeout(pollTimer);
			pollTimer = setTimeout(function(){ loadState(true); }, 2000);
		} else {
			$j('#vk_check_status').hide();
		}
	});
}

function renderAll() {
	if (!vkData) return;
	var cfg = vkData.config || {};
	var nodes = cfg.nodes || [];
	var subs = cfg.subscriptions || [];
	var devs = vkData.devices || [];

	var okCnt = 0, proxiedDevs = 0;
	for (var i = 0; i < nodes.length; i++) if (nodes[i].status === 'ok') okCnt++;
	for (var j = 0; j < devs.length; j++) if (devs[j].mode === 'proxy') proxiedDevs++;

	$j('#st_xray').html(vkData.xray_running
		? '<span class="vk-badge vk-ok">ĐANG CHẠY</span>'
		: '<span class="vk-badge vk-fail">ĐÃ DỪNG</span>');
	$j('#st_nodes').text(okCnt + ' sống / ' + nodes.length + ' tổng');
	$j('#st_devs').text(proxiedDevs + ' qua Proxy / ' + devs.length + ' máy');
	$j('#st_time').text(vkData.router_time || '');

	$j('#g_enabled').prop('checked', !!cfg.enabled);
	$j('#g_webrtc').prop('checked', !!cfg.global_block_webrtc);
	$j('#g_apiso').prop('checked', !!cfg.global_ap_isolation);
	$j('#g_def_mode').val(cfg.default_mode || 'direct');

	var defOpts = '<option value="">-- Chọn Proxy mặc định --</option>';
	for (var i = 0; i < nodes.length; i++) {
		var n = nodes[i];
		var lbl = '[' + n.protocol.toUpperCase() + '] ' + n.name;
		if (n.status === 'ok') lbl += ' (' + n.latency_ms + 'ms - ' + (n.exit_ip || '') + ')';
		defOpts += '<option value="' + escHtml(n.id) + '">' + escHtml(lbl) + '</option>';
	}
	$j('#g_def_node').html(defOpts).val(cfg.default_node_id || '');
	$j('#g_def_node').toggle((cfg.default_mode || 'direct') === 'proxy');

	renderDevices(devs, nodes);
	renderNodes(nodes);
	renderSubs(subs);
}

function renderDevices(devs, nodes) {
	var tbody = $j('#tbl_devices tbody');
	tbody.empty();
	if (!devs.length) {
		tbody.append('<tr><td colspan="8" style="text-align:center;color:#777;">Chưa phát hiện thiết bị nào trong LAN.</td></tr>');
		return;
	}
	for (var i = 0; i < devs.length; i++) {
		var d = devs[i];
		var macId = d.mac.replace(/:/g, '');
		var dot = d.online ? '<span class="vk-dot vk-dot-on" title="Đang kết nối"></span>' : '<span class="vk-dot vk-dot-off" title="Ngoại tuyến"></span>';

		var nodeOpts = '<option value="">-- Chọn VPN / Proxy --</option>';
		for (var k = 0; k < nodes.length; k++) {
			var n = nodes[k];
			var tag = '[' + n.protocol.toUpperCase() + '] ' + n.name;
			if (n.status === 'ok') tag += ' (' + n.latency_ms + 'ms | ' + (n.country || n.exit_ip) + ')';
			else if (n.status === 'fail') tag += ' [LỖI]';
			var sel = (d.node_id === n.id) ? ' selected' : '';
			nodeOpts += '<option value="' + escHtml(n.id) + '"' + sel + '>' + escHtml(tag) + '</option>';
		}

		var tr = '<tr id="dev_row_' + macId + '">' +
			'<td>' + dot + '<b>' + escHtml(d.hostname) + '</b><div class="vk-small">' + escHtml(d.ip || '-') + ' | ' + escHtml(d.mac) + '</div></td>' +
			'<td><select class="vk-mode" id="dm_' + macId + '" onchange="onDevModeChange(\'' + macId + '\')">' +
				'<option value="direct"' + (d.mode==='direct'?' selected':'') + '>Mạng gốc</option>' +
				'<option value="proxy"' + (d.mode==='proxy'?' selected':'') + '>VPN / Proxy</option>' +
				'<option value="block"' + (d.mode==='block'?' selected':'') + '>Chặn mạng</option>' +
			'</select></td>' +
			'<td><select class="vk-select" id="dn_' + macId + '" ' + (d.mode!=='proxy'?'disabled':'') + '>' + nodeOpts + '</select></td>' +
			'<td class="vk-chk-col"><input type="checkbox" id="dks_' + macId + '" ' + (d.kill_switch?'checked':'') + ' title="Khóa cứng WAN gốc chống lộ IP"></td>' +
			'<td class="vk-chk-col"><input type="checkbox" id="dw_' + macId + '" ' + (d.block_webrtc?'checked':'') + ' title="Chặn STUN/TURN/QUIC/mDNS"></td>' +
			'<td class="vk-chk-col"><input type="checkbox" id="di_' + macId + '" ' + (d.isolate?'checked':'') + ' title="Cô lập L2/L3 giữa các thiết bị LAN"></td>' +
			'<td class="vk-chk-col"><input type="checkbox" id="da_' + macId + '" ' + (d.block_admin_ui?'checked':'') + ' title="Chặn truy cập trang quản trị router"></td>' +
			'<td><button type="button" class="btn btn-mini btn-primary" onclick="saveDevice(\'' + escHtml(d.mac) + '\',\'' + escHtml(d.hostname) + '\',\'' + escHtml(d.ip) + '\')">Áp dụng</button></td>' +
		'</tr>';
		tbody.append(tr);
	}
}

function onDevModeChange(macId) {
	var m = $j('#dm_' + macId).val();
	$j('#dn_' + macId).prop('disabled', m !== 'proxy');
	if (m === 'proxy') $j('#dks_' + macId).prop('checked', true);
}

function saveDevice(mac, name, ip) {
	var macId = mac.replace(/:/g, '');
	var mode = $j('#dm_' + macId).val();
	var nodeId = $j('#dn_' + macId).val();
	if (mode === 'proxy' && !nodeId) {
		showToast('Vui lòng chọn 1 node VPN/Proxy cho thiết bị ' + name, true);
		return;
	}
	var payload = {
		action: 'set_device',
		mac: mac,
		name: name,
		last_ip: ip,
		mode: mode,
		node_id: nodeId,
		kill_switch: $j('#dks_' + macId).is(':checked'),
		block_webrtc: $j('#dw_' + macId).is(':checked'),
		isolate: $j('#di_' + macId).is(':checked'),
		block_admin_ui: $j('#da_' + macId).is(':checked')
	};
	showToast('Đang áp dụng nóng cho ' + name + ' (các thiết bị khác giữ nguyên kết nối)...', false);
	apiPost(payload, function(res) {
		if (!res || !res.ok) {
			showToast((res && res.error) ? res.error : 'Áp dụng thất bại', true);
			return;
		}
		showToast('Đã chuyển cấu hình cho ' + name + ' thành công — không ảnh hưởng thiết bị khác!', false);
		loadState(true);
	});
}

function addManualDevice() {
	var mac = $j('#m_mac').val().trim().toUpperCase().replace(/-/g, ':');
	var name = $j('#m_name').val().trim() || ('Thiết bị ' + mac);
	if (!/^([0-9A-F]{2}:){5}[0-9A-F]{2}$/.test(mac)) {
		showToast('Địa chỉ MAC không hợp lệ (ví dụ: AA:BB:CC:11:22:33)', true);
		return;
	}
	apiPost({
		action: 'set_device', mac: mac, name: name, mode: 'direct',
		kill_switch: true, block_webrtc: false, isolate: false, block_admin_ui: false
	}, function(res) {
		if (!res || !res.ok) { showToast((res && res.error) ? res.error : 'Không thêm được thiết bị', true); return; }
		$j('#m_mac').val(''); $j('#m_name').val('');
		showToast('Đã thêm thiết bị ' + mac, false);
		loadState(true);
	});
}

function saveGlobal() {
	var payload = {
		action: 'set_global',
		enabled: $j('#g_enabled').is(':checked'),
		global_block_webrtc: $j('#g_webrtc').is(':checked'),
		global_ap_isolation: $j('#g_apiso').is(':checked'),
		default_mode: $j('#g_def_mode').val(),
		default_node_id: $j('#g_def_node').val()
	};
	if (payload.default_mode === 'proxy' && !payload.default_node_id) {
		showToast('Vui lòng chọn Proxy mặc định hoặc chuyển sang Mạng gốc', true);
		return;
	}
	apiPost(payload, function(res) {
		if (!res || !res.ok) { showToast((res && res.error) ? res.error : 'Lưu cấu hình chung lỗi', true); return; }
		showToast('Đã lưu và áp dụng cấu hình chung thành công!', false);
		loadState(true);
	});
}

function syncTimeNow() {
	showToast('Đang đồng bộ ngày giờ từ Mạng / SIM 4G-5G...', false);
	apiGet('sync_time', '', function(res) {
		if (!res || !res.ok) { showToast('Đồng bộ giờ chưa thành công', true); return; }
		$j('#st_time').text(res.router_time || '');
		showToast('Đã đồng bộ chuẩn giờ hệ thống: ' + (res.router_time || ''), false);
	});
}

function renderNodes(nodes) {
	var q = ($j('#node_filter').val() || '').toLowerCase();
	var tbody = $j('#tbl_nodes tbody');
	tbody.empty();
	var shown = 0;
	for (var i = 0; i < nodes.length; i++) {
		var n = nodes[i];
		var hay = (n.name + ' ' + n.protocol + ' ' + n.host + ':' + n.port + ' ' + (n.exit_ip||'') + ' ' + (n.country||'')).toLowerCase();
		if (q && hay.indexOf(q) < 0) continue;
		shown++;

		var stHtml = '<span class="vk-badge vk-wait">Chưa check</span>';
		if (n.status === 'ok') stHtml = '<span class="vk-badge vk-ok">SỐNG (' + n.latency_ms + ' ms)</span>';
		else if (n.status === 'fail') stHtml = '<span class="vk-badge vk-fail" title="' + escHtml(n.check_err||'') + '">CHẾT</span>';

		var ipInfo = n.exit_ip ? ('<b>' + escHtml(n.exit_ip) + '</b><div class="vk-small">' + escHtml(n.country||'') + (n.isp ? ' - ' + escHtml(n.isp) : '') + '</div>') : '<span class="vk-small">' + escHtml(n.check_err || '-') + '</span>';

		tbody.append('<tr>' +
			'<td><b>' + escHtml(n.name) + '</b><div class="vk-small">' + escHtml(n.host + ':' + n.port) + (n.tls && n.tls !== 'none' ? ' [' + escHtml(n.tls.toUpperCase()) + ']' : '') + '</div></td>' +
			'<td><span class="vk-badge vk-proto">' + escHtml(n.protocol) + '</span></td>' +
			'<td>' + stHtml + '</td>' +
			'<td>' + ipInfo + '</td>' +
			'<td style="white-space:nowrap;">' +
				'<button type="button" class="btn btn-mini btn-info" id="chkbtn_' + escHtml(n.id) + '" onclick="checkOneNode(\'' + escHtml(n.id) + '\')">Check</button> ' +
				'<button type="button" class="btn btn-mini btn-danger" onclick="deleteNode(\'' + escHtml(n.id) + '\')">Xóa</button>' +
			'</td>' +
		'</tr>');
	}
	if (!shown) {
		tbody.append('<tr><td colspan="5" style="text-align:center;color:#777;">Chưa có node VPN/Proxy nào. Hãy dán danh sách ở khung phía trên hoặc nhập LinkSub!</td></tr>');
	}
}

function importBulkNodes() {
	var text = $j('#bulk_text').val();
	if (!text.trim()) { showToast('Vui lòng dán danh sách VPN/Proxy vào ô nhập!', true); return; }
	apiPost({ action: 'import_nodes', text: text, default_raw_proto: $j('#bulk_raw_proto').val() }, function(res) {
		if (!res || !res.ok) { showToast((res && res.error) ? res.error : 'Nhập hàng loạt thất bại', true); return; }
		$j('#bulk_text').val('');
		showToast('Đã nhập thành công: +' + res.added + ' mới, ' + res.updated + ' cập nhật!', false);
		loadState(true);
	});
}

function checkOneNode(id) {
	var btn = $j('#chkbtn_' + id);
	btn.prop('disabled', true).text('...');
	apiPost({ action: 'check_node', node_id: id }, function(res) {
		btn.prop('disabled', false).text('Check');
		if (!res || !res.ok) { showToast((res && res.error) ? res.error : 'Lỗi kiểm tra node', true); return; }
		var n = res.node;
		if (n.status === 'ok') showToast(n.name + ': SỐNG (' + n.latency_ms + 'ms) - IP: ' + n.exit_ip + ' (' + n.country + ')', false);
		else showToast(n.name + ': CHẾT (' + (n.check_err || 'Timeout') + ')', true);
		loadState(true);
	});
}

function checkAllNodes() {
	apiPost({ action: 'check_all' }, function(res) {
		if (!res || !res.ok) { showToast((res && res.error) ? res.error : 'Không thể bắt đầu Check All', true); return; }
		showToast('Đang kiểm tra song song ' + (res.total || 0) + ' node...', false);
		loadState(true);
	});
}

function deleteNode(id) {
	apiPost({ action: 'delete_node', node_id: id }, function(res) {
		if (!res || !res.ok) { showToast((res && res.error) ? res.error : 'Không thể xóa node', true); return; }
		showToast('Đã xóa node.', false);
		loadState(true);
	});
}

function clearDeadNodes() {
	apiPost({ action: 'clear_dead_nodes' }, function(res) {
		if (!res || !res.ok) { showToast((res && res.error) ? res.error : 'Lỗi dọn node chết', true); return; }
		showToast('Đã dọn ' + (res.removed || 0) + ' node chết.', false);
		loadState(true);
	});
}

function renderSubs(subs) {
	var tbody = $j('#tbl_subs tbody');
	tbody.empty();
	if (!subs.length) {
		tbody.append('<tr><td colspan="5" style="text-align:center;color:#777;">Chưa có LinkSub VPN nào.</td></tr>');
		return;
	}
	for (var i = 0; i < subs.length; i++) {
		var s = subs[i];
		tbody.append('<tr>' +
			'<td><b>' + escHtml(s.name) + '</b></td>' +
			'<td style="word-break:break-all;max-width:250px;">' + escHtml(s.url) + '</td>' +
			'<td>' + s.node_count + '</td>' +
			'<td>' + escHtml(s.updated_at || '-') + '</td>' +
			'<td style="white-space:nowrap;">' +
				'<button type="button" class="btn btn-mini btn-info" onclick="updateSub(\'' + escHtml(s.id) + '\')">Cập nhật</button> ' +
				'<button type="button" class="btn btn-mini btn-danger" onclick="deleteSub(\'' + escHtml(s.id) + '\')">Xóa</button>' +
			'</td>' +
		'</tr>');
	}
}

function addSub() {
	var name = $j('#sub_name').val().trim();
	var url = $j('#sub_url').val().trim();
	if (!url) { showToast('Vui lòng nhập đường dẫn LinkSub', true); return; }
	showToast('Đang tải và giải mã LinkSub...', false);
	apiPost({ action: 'add_sub', sub_name: name, sub_url: url }, function(res) {
		if (!res || !res.ok) { showToast((res && res.error) ? res.error : 'Tải LinkSub thất bại', true); return; }
		$j('#sub_name').val(''); $j('#sub_url').val('');
		showToast('Đã tải thành công ' + res.count + ' node từ LinkSub!', false);
		loadState(true);
	});
}

function updateSub(id) {
	showToast('Đang cập nhật lại LinkSub...', false);
	apiPost({ action: 'update_sub', sub_id: id }, function(res) {
		if (!res || !res.ok) { showToast((res && res.error) ? res.error : 'Cập nhật LinkSub thất bại', true); return; }
		showToast('Đã cập nhật LinkSub: ' + res.count + ' node!', false);
		loadState(true);
	});
}

function deleteSub(id) {
	apiPost({ action: 'delete_sub', sub_id: id }, function(res) {
		if (!res || !res.ok) { showToast((res && res.error) ? res.error : 'Không thể xóa LinkSub', true); return; }
		showToast('Đã xóa LinkSub.', false);
		loadState(true);
	});
}

// =========================================================================
// TAB 4: 4G/5G MODEM SIGNAL, SMS (VIETNAMESE UCS2) & REAL-TIME TRAFFIC CHART
// =========================================================================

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
			html += '<div class="vk-sms-item">' +
				'<div style="display:flex;justify-content:space-between;">' +
					'<span><b>' + escHtml(s.sender || 'Không rõ') + '</b>' + (s.unread ? ' <span class="vk-badge vk-proto">MỚI</span>' : '') + '</span>' +
					'<span><span class="vk-small">' + escHtml(s.timestamp || '') + '</span> ' +
					'<button type="button" class="btn btn-mini btn-danger" onclick=\'deleteSMS(' + idxs + ',false)\'>Xóa</button></span>' +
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

function deleteSMS(indices, all) {
	if (all && !confirm('Xóa toàn bộ tin nhắn SMS trên SIM?')) return;
	var selPort = $j('#modem_port_sel').val() || '';
	apiPost({ action: 'sms_delete', port: selPort, sms_indices: indices, delete_all: !!all }, function(res) {
		if (!res || !res.ok) { showToast((res && res.error) ? res.error : 'Xóa SMS lỗi', true); return; }
		showToast('Đã xóa SMS.', false);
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

	var maxV = 64; // min scale 64 KB/s
	for (var i = 0; i < trafficHistory.length; i++) {
		if (trafficHistory[i].rx > maxV) maxV = trafficHistory[i].rx;
		if (trafficHistory[i].tx > maxV) maxV = trafficHistory[i].tx;
	}
	maxV = maxV * 1.15;

	// Grid lines
	ctx.strokeStyle = '#eceff1';
	ctx.lineWidth = 1;
	ctx.fillStyle = '#888';
	ctx.font = '10px sans-serif';
	for (var g = 0; g <= 4; g++) {
		var y = h - 18 - ((h - 28) * g / 4);
		ctx.beginPath(); ctx.moveTo(45, y); ctx.lineTo(w - 8, y); ctx.stroke();
		var val = (maxV * g / 4);
		var lbl = val >= 1024 ? (val/1024).toFixed(1) + 'M' : Math.round(val) + 'K';
		ctx.fillText(lbl, 4, y + 3);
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

function loadLogs() {
	apiGet('logs', '', function(res) {
		if (!res || !res.ok) return;
		$j('#log_app').val(res.app_log || '(Chưa có nhật ký)');
		$j('#log_xray').val(res.xray_log || '(Chưa có nhật ký Xray)');
	});
}

function vkBoot() {
	if (isEmbed) {
		$j('body').addClass('vk-embed-body');
		$j('#vk_outer_header, #vk_outer_sidebar, #footer').hide();
		$j('#vk_main_col').removeClass('span9').addClass('span12');
		$j('#vk_expand_btn').show();
	} else {
		show_banner(0);
		show_menu(8, -1, 0);
		show_footer();
	}

	var initTab = 'devices';
	var hash = (location.hash || '').replace('#', '');
	if (hash === 'devices' || hash === 'nodes' || hash === 'subs' || hash === 'modem' || hash === 'logs') {
		initTab = hash;
	} else {
		try {
			var saved = sessionStorage.getItem('vk_tab');
			if (saved === 'devices' || saved === 'nodes' || saved === 'subs' || saved === 'modem' || saved === 'logs') initTab = saved;
		} catch(e) {}
	}
	switchTab(initTab);
	loadState();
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

	<div class="container-fluid" style="padding:0;">
		<div class="row-fluid">
			<div id="vk_outer_sidebar" class="span3">
				<div class="well sidebar-nav side_nav" style="padding: 0px;">
					<ul id="mainMenu" class="clearfix"></ul>
					<ul class="clearfix">
						<li><div id="subMenu" class="accordion"></div></li>
					</ul>
				</div>
			</div>

			<div id="vk_main_col" class="span9">
				<div class="box well grad_colour_dark_blue" style="margin-bottom:0;">
					<h2 class="box_head round_top" style="display:flex;justify-content:space-between;align-items:center;">
						<span>VPN / Proxy Pro &amp; Modem 4G/5G</span>
						<a id="vk_expand_btn" href="/vkproxy.asp" target="_top" class="btn btn-mini btn-info" style="display:none;margin-right:8px;">Mở toàn màn hình</a>
					</h2>
					<div class="round_bottom" style="padding: 10px;">

						<div id="vk_toast" class="vk-toast"></div>

						<div class="vk-card">
							<table width="100%">
								<tr>
									<td><b>Xray:</b> <span id="st_xray">...</span></td>
									<td><b>Node:</b> <span id="st_nodes">...</span></td>
									<td><b>LAN:</b> <span id="st_devs">...</span></td>
									<td style="text-align:right;white-space:nowrap;">
										<span id="st_time" class="vk-small" style="font-weight:bold;color:#333;margin-right:4px;"></span>
										<button type="button" class="btn btn-mini" onclick="syncTimeNow()" title="Đồng bộ giờ chuẩn từ Mạng hoặc SIM 4G/5G không cần data">Đồng bộ giờ</button>
										<button type="button" class="btn btn-mini btn-primary" onclick="loadState()">Làm mới</button>
									</td>
								</tr>
							</table>
						</div>

						<ul class="nav nav-tabs vk-tabs" id="vk_nav">
							<li id="tab_li_devices" class="active"><a href="javascript:void(0)" onclick="switchTab('devices', this)">1. Thiết bị LAN</a></li>
							<li id="tab_li_nodes"><a href="javascript:void(0)" onclick="switchTab('nodes', this)">2. Kho VPN/Proxy &amp; Check</a></li>
							<li id="tab_li_subs"><a href="javascript:void(0)" onclick="switchTab('subs', this)">3. LinkSub</a></li>
							<li id="tab_li_modem"><a href="javascript:void(0)" onclick="switchTab('modem', this)">4. 4G/5G — Sóng, SMS &amp; Biểu đồ</a></li>
							<li id="tab_li_logs"><a href="javascript:void(0)" onclick="switchTab('logs', this)">5. Nhật ký</a></li>
						</ul>

						<!-- TAB 1: DEVICES -->
						<div id="pane_devices" class="vk-pane">
							<div class="vk-card">
								<div style="margin-bottom:6px;">
									<label style="display:inline-block;margin-right:15px;"><input type="checkbox" id="g_enabled"> <b>Bật hệ thống VPN / Proxy Pro</b></label>
									<label style="display:inline-block;margin-right:15px;"><input type="checkbox" id="g_webrtc"> Chặn WebRTC toàn cục</label>
									<label style="display:inline-block;margin-right:15px;"><input type="checkbox" id="g_apiso"> Cô lập Wi-Fi nội bộ (AP Isolation)</label>
								</div>
								<div>
									<b>Mặc định cho máy mới:</b>
									<select id="g_def_mode" class="vk-mode" onchange="$j('#g_def_node').toggle($j(this).val()==='proxy')">
										<option value="direct">Mạng gốc</option>
										<option value="proxy">Qua Proxy mặc định</option>
										<option value="block">Chặn mạng</option>
									</select>
									<select id="g_def_node" class="vk-select" style="display:none;"></select>
									<button type="button" class="btn btn-small btn-success" onclick="saveGlobal()" style="margin-left:8px;">Lưu cấu hình chung</button>
								</div>
								<div class="vk-small" style="margin-top:6px;">
									* <b>Chuyển nóng độc lập (Hot-Swap) + Kill-Switch cứng</b>: đổi Proxy 1 máy không ảnh hưởng các máy khác và tuyệt đối không lộ IP gốc.
								</div>
							</div>

							<table class="table table-bordered table-striped vk-table" id="tbl_devices">
								<thead>
									<tr>
										<th>Thiết bị (IP / MAC)</th>
										<th>Chế độ</th>
										<th>Node VPN / Proxy riêng</th>
										<th class="vk-chk-col" title="Khóa cứng WAN gốc chống lộ IP">Kill-Switch</th>
										<th class="vk-chk-col" title="Chặn STUN/TURN/QUIC/mDNS">WebRTC</th>
										<th class="vk-chk-col" title="Cô lập L2/L3 giữa các máy trong LAN">Cô lập</th>
										<th class="vk-chk-col" title="Chặn truy cập trang quản trị router">Chặn Admin</th>
										<th>Lưu</th>
									</tr>
								</thead>
								<tbody><tr><td colspan="8" style="text-align:center;color:#777;">Đang tải danh sách thiết bị...</td></tr></tbody>
							</table>

							<div class="vk-card">
								<b>Thêm thiết bị theo MAC:</b>
								<input type="text" id="m_mac" placeholder="AA:BB:CC:DD:EE:FF" style="width:145px;margin:0 5px;">
								<input type="text" id="m_name" placeholder="Tên gợi nhớ" style="width:155px;margin:0 5px;">
								<button type="button" class="btn btn-small btn-info" onclick="addManualDevice()">Thêm</button>
							</div>
						</div>

						<!-- TAB 2: NODES & BULK IMPORT -->
						<div id="pane_nodes" class="vk-pane" style="display:none;">
							<div class="vk-card">
								<b>Nhập hàng loạt VPN / Proxy</b>
								<span class="vk-small">(<code>vmess://</code>, <code>vless://</code>, <code>trojan://</code>, <code>ss://</code>, <code>socks5://</code>, <code>http://</code>, <code>ip:port:user:pass</code>, <code>ip:port</code> hoặc Base64)</span>
								<textarea id="bulk_text" rows="4" style="width:98%;margin-top:6px;font-family:monospace;font-size:12px;" placeholder="vless://...&#10;vmess://...&#10;socks5://user:pass@1.2.3.4:1080#Proxy-VN&#10;1.2.3.4:8080:user:pass"></textarea>
								<div style="margin-top:6px;">
									Mặc định dòng thô:
									<select id="bulk_raw_proto" style="width:95px;margin:0 6px 0 4px;height:26px;">
										<option value="socks5">SOCKS5</option>
										<option value="http">HTTP</option>
									</select>
									<button type="button" class="btn btn-small btn-primary" onclick="importBulkNodes()">Nhập danh sách</button>
									<button type="button" class="btn btn-small btn-info" onclick="checkAllNodes()" style="margin-left:6px;">Check tất cả</button>
									<button type="button" class="btn btn-small btn-warning" onclick="clearDeadNodes()" style="margin-left:4px;">Xóa node chết</button>
									<span id="vk_check_status" style="display:none;margin-left:8px;font-weight:bold;color:#2980b9;"></span>
								</div>
							</div>

							<div style="margin-bottom:8px;">
								<input type="text" id="node_filter" placeholder="Lọc theo tên, giao thức, IP, quốc gia..." style="width:300px;margin-bottom:0;" onkeyup="if(vkData) renderNodes(vkData.config.nodes||[])">
							</div>

							<table class="table table-bordered table-striped vk-table" id="tbl_nodes">
								<thead>
									<tr>
										<th>Tên Node / Máy chủ</th>
										<th>Loại</th>
										<th>Trạng thái / Ping</th>
										<th>IP thoát / Quốc gia / ISP</th>
										<th>Thao tác</th>
									</tr>
								</thead>
								<tbody></tbody>
							</table>
						</div>

						<!-- TAB 3: SUBSCRIPTIONS -->
						<div id="pane_subs" class="vk-pane" style="display:none;">
							<div class="vk-card">
								<b>Thêm Link Subscription (LinkSub VPN / Proxy):</b>
								<div style="margin-top:6px;">
									<input type="text" id="sub_name" placeholder="Tên gói (VD: Sub VN)" style="width:140px;margin-right:6px;">
									<input type="text" id="sub_url" placeholder="https://example.com/sub/..." style="width:340px;margin-right:6px;">
									<button type="button" class="btn btn-small btn-primary" onclick="addSub()">Tải &amp; Lưu</button>
								</div>
							</div>
							<table class="table table-bordered table-striped vk-table" id="tbl_subs">
								<thead>
									<tr><th>Tên LinkSub</th><th>URL</th><th>Node</th><th>Cập nhật</th><th>Thao tác</th></tr>
								</thead>
								<tbody></tbody>
							</table>
						</div>

						<!-- TAB 4: 4G/5G MODEM SIGNAL, SMS & REALTIME TRAFFIC CHART -->
						<div id="pane_modem" class="vk-pane" style="display:none;">
							<div class="vk-card">
								<div style="display:flex;justify-content:space-between;align-items:center;flex-wrap:wrap;gap:6px;">
									<div id="modem_sig_box"><span class="vk-small">Đang quét card 4G/5G USB...</span></div>
									<div>
										Cổng AT:
										<select id="modem_port_sel" style="width:130px;height:26px;margin:0 4px;" onchange="loadModemStatus()"></select>
										<button type="button" class="btn btn-mini btn-info" onclick="loadModemStatus()">Quét sóng</button>
									</div>
								</div>
								<div id="modem_metrics" class="vk-metric-grid"></div>
							</div>

							<!-- Live Bandwidth Chart -->
							<div class="vk-card">
								<div style="display:flex;justify-content:space-between;align-items:center;flex-wrap:wrap;margin-bottom:6px;">
									<b>Biểu đồ lưu lượng mạng thời gian thực</b>
									<div>
										Giao diện:
										<select id="traf_iface" style="width:180px;height:26px;margin:0;" onchange="trafficHistory=[];loadTrafficOnce()"></select>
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

							<!-- SMS Manager -->
							<div class="vk-card">
								<div style="display:flex;justify-content:space-between;align-items:center;margin-bottom:6px;">
									<b>Quản lý tin nhắn SMS (Hỗ trợ Tiếng Việt có dấu)</b>
									<div>
										<button type="button" class="btn btn-mini btn-info" onclick="loadSMS()">Đọc hộp thư SMS</button>
										<button type="button" class="btn btn-mini btn-danger" onclick="deleteSMS([], true)">Xóa hết SMS</button>
									</div>
								</div>
								<div style="margin-bottom:8px;">
									<input type="text" id="sms_to" placeholder="Số nhận (VD: 191, 888, 999)" style="width:155px;margin-right:5px;">
									<input type="text" id="sms_body" placeholder="Nội dung SMS (VD: KTTK)" style="width:270px;margin-right:5px;">
									<button type="button" class="btn btn-small btn-success" onclick="sendSMSNow()">Gửi SMS</button>
								</div>
								<div id="sms_list_box"><span class="vk-small">Bấm "Đọc hộp thư SMS" để tải tin nhắn từ SIM 4G/5G.</span></div>
							</div>

							<!-- AT Console -->
							<div class="vk-card">
								<b>Gửi lệnh AT trực tiếp (Khóa Band 4G/5G / Kiểm tra modem):</b>
								<div style="margin-top:6px;">
									<input type="text" id="at_input" placeholder="VD: ATI hoặc AT+QENG=&quot;servingcell&quot; hoặc AT+CFUN=1,1" style="width:360px;margin-right:6px;">
									<button type="button" class="btn btn-small btn-primary" onclick="sendCustomAT()">Gửi lệnh AT</button>
								</div>
								<textarea id="at_output" rows="3" style="width:98%;margin-top:6px;font-family:monospace;font-size:11px;" readonly></textarea>
							</div>
						</div>

						<!-- TAB 5: LOGS -->
						<div id="pane_logs" class="vk-pane" style="display:none;">
							<div style="margin-bottom:8px;">
								<button type="button" class="btn btn-small btn-info" onclick="loadLogs()">Tải lại Nhật ký</button>
							</div>
							<b>Nhật ký VKProxy (Chuyển Proxy / Tường lửa / 4G-5G):</b>
							<textarea id="log_app" class="vk-log" readonly></textarea>
							<br><br>
							<b>Nhật ký lõi Xray-core:</b>
							<textarea id="log_xray" class="vk-log" readonly></textarea>
						</div>

					</div>
				</div>
			</div>
		</div>
	</div>

	<div id="footer"></div>
</div>

<script>
vkBoot();
</script>
</body>
</html>
