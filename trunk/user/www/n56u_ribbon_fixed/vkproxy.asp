<!DOCTYPE html>
<html>
<head>
<title><#Web_Title#> - VPN &amp; Proxy</title>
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
.vk-table-wrap { width: 100%; overflow-x: auto; -webkit-overflow-scrolling: touch; margin-bottom: 10px; }
.vk-table { width: 100%; max-width: 100%; margin-bottom: 0 !important; }
.vk-table th, .vk-table td { vertical-align: middle !important; font-size: 11px; padding: 4px 4px !important; line-height: 1.3; }
.vk-dev-cell { max-width: 145px; word-break: break-word; }
.vk-select { width: 100%; max-width: 155px; min-width: 110px; margin-bottom: 0 !important; font-size: 11px; height: 24px; padding: 1px 2px; box-sizing: border-box; }
.vk-mode { width: 112px; max-width: 100%; margin-bottom: 0 !important; font-size: 11px; height: 24px; padding: 1px 2px; box-sizing: border-box; }
.vk-g-mode { width: 165px; margin-bottom: 0 !important; font-size: 12px; height: 26px; padding: 2px 4px; }
.vk-g-select { width: 215px; max-width: 100%; margin-bottom: 0 !important; font-size: 12px; height: 26px; padding: 2px 4px; }
.vk-toast { display:none; padding: 8px 12px; border-radius: 4px; margin-bottom: 10px; font-weight: bold; }
.vk-toast-ok { background: #dff0d8; color: #3c763d; border: 1px solid #d6e9c6; }
.vk-toast-err { background: #f2dede; color: #a94442; border: 1px solid #ebccd1; }
.vk-log { width: 98%; height: 200px; font-family: monospace; font-size: 11px; background: #1e1e1e; color: #d4d4d4; padding: 8px; }
.vk-chk-col { text-align: center !important; white-space: nowrap; width: 44px; }
.vk-small { font-size: 10.5px; color: #666; line-height: 1.25; }
.vk-embed-body { background: #fff !important; padding: 6px !important; margin: 0 !important; }
</style>

<script>
var $j = jQuery.noConflict();
var vkData = null;
var isEmbed = (location.search.indexOf('embed=1') >= 0);
var pollTimer = null;
var retryCount = 0;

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
		error: function(xhr, status) { if (cb) cb({ ok: false, error: 'Lỗi kết nối (' + status + ')' }); }
	});
}

function apiPost(payload, cb) {
	$j.ajax({
		url: '/vkproxy.cgi?_=' + (new Date().getTime()), type: 'POST', cache: false,
		contentType: 'application/json; charset=utf-8', data: JSON.stringify(payload), dataType: 'json', timeout: 36000,
		success: function(res) { if (cb) cb(res); },
		error: function(xhr, status) { if (cb) cb({ ok: false, error: 'Lỗi kết nối (' + status + ')' }); }
	});
}

function escHtml(s) {
	if (s === null || s === undefined) return '';
	return String(s).replace(/&/g,'&amp;').replace(/</g,'&lt;').replace(/>/g,'&gt;').replace(/"/g,'&quot;');
}

function switchTab(id) {
	try { sessionStorage.setItem('vk_tab', id); } catch(e) {}
	$j('.vk-pane').hide();
	$j('#pane_' + id).show();
	$j('#vk_nav li').removeClass('active');
	$j('#tab_li_' + id).addClass('active');
	if (id === 'logs') loadLogs();
}

function loadState(silent) {
	apiGet('state', '', function(res) {
		if (!res || !res.ok) {
			if (retryCount < 6) {
				retryCount++;
				setTimeout(function(){ loadState(true); }, 1000);
			}
			if (!silent) showToast((res && res.error) ? res.error : 'Đang kết nối lại tới dịch vụ...', true);
			return;
		}
		retryCount = 0;
		vkData = res;
		renderAll();
		if (res.checking) {
			$j('#vk_check_status').text('Đang kiểm tra: ' + res.check_prog + ' / ' + res.check_total + ' máy chủ...').show();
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
	var defIsProxy = (cfg.default_mode === 'proxy' && !!cfg.default_node_id);
	for (var j = 0; j < devs.length; j++) {
		var dm = devs[j].mode || 'default';
		if (dm === 'proxy' || (dm === 'default' && defIsProxy)) proxiedDevs++;
	}

	$j('#st_service').html(vkData.xray_running
		? '<span class="vk-badge vk-ok">ĐANG HOẠT ĐỘNG</span>'
		: '<span class="vk-badge vk-fail">ĐÃ TẮT</span>');
	$j('#st_nodes').text(okCnt + ' khả dụng / ' + nodes.length + ' tổng');
	$j('#st_devs').text(proxiedDevs + ' đang dùng Proxy / ' + devs.length + ' thiết bị');
	$j('#st_time').text(vkData.router_time || '').attr('title', vkData.time_sync_source ? ('Nguồn giờ: ' + vkData.time_sync_source) : '');

	$j('#g_enabled').prop('checked', !!cfg.enabled);
	$j('#g_webrtc').prop('checked', !!cfg.global_block_webrtc);
	$j('#g_apiso').prop('checked', !!cfg.global_ap_isolation);
	$j('#g_def_mode').val(cfg.default_mode || 'direct');

	var defOpts = '<option value="">-- Chọn VPN / Proxy mặc định --</option>';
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

function getDefaultDesc(cfg, nodes) {
	var dm = (cfg && cfg.default_mode) || 'direct';
	if (dm === 'block') return 'Ngắt mạng';
	if (dm === 'proxy') {
		var nid = cfg.default_node_id || '';
		for (var i = 0; i < nodes.length; i++) {
			if (nodes[i].id === nid) return '[' + nodes[i].protocol.toUpperCase() + '] ' + nodes[i].name;
		}
		return 'Chưa chọn máy chủ mặc định';
	}
	return 'Mạng gốc (Trực tiếp)';
}

function renderDevices(devs, nodes) {
	var tbody = $j('#tbl_devices tbody');
	tbody.empty();
	if (!devs.length) {
		tbody.append('<tr><td colspan="8" style="text-align:center;color:#777;">Chưa phát hiện thiết bị nào đang kết nối.</td></tr>');
		return;
	}
	var cfg = (vkData && vkData.config) || {};
	var defDesc = getDefaultDesc(cfg, nodes);

	for (var i = 0; i < devs.length; i++) {
		var d = devs[i];
		var mode = d.mode || 'default';
		var macId = d.mac.replace(/:/g, '');
		var dot = d.online ? '<span class="vk-dot vk-dot-on" title="Đang kết nối"></span>' : '<span class="vk-dot vk-dot-off" title="Ngoại tuyến"></span>';

		var nodeOpts = '<option value="">-- Chọn VPN / Proxy --</option>';
		for (var k = 0; k < nodes.length; k++) {
			var n = nodes[k];
			var tag = '[' + n.protocol.toUpperCase() + '] ' + n.name;
			if (n.status === 'ok') tag += ' (' + n.latency_ms + 'ms | ' + (n.country || n.exit_ip) + ')';
			else if (n.status === 'fail') tag += ' [Lỗi]';
			var sel = (d.node_id === n.id) ? ' selected' : '';
			nodeOpts += '<option value="' + escHtml(n.id) + '"' + sel + '>' + escHtml(tag) + '</option>';
		}

		var defHintHtml = '<div id="ddh_' + macId + '" class="vk-small" style="margin-top:2px;color:#2980b9;word-break:break-word;' + (mode==='default'?'':'display:none;') + '">↳ Theo: <b>' + escHtml(defDesc) + '</b></div>';

		tbody.append('<tr id="dev_row_' + macId + '">' +
			'<td class="vk-dev-cell">' + dot + '<b>' + escHtml(d.hostname) + '</b><div class="vk-small">' + escHtml(d.ip || '-') + '<br>' + escHtml(d.mac) + '</div></td>' +
			'<td><select class="vk-mode" id="dm_' + macId + '" onchange="onDevModeChange(\'' + macId + '\')">' +
				'<option value="default"' + (mode==='default'?' selected':'') + '>Theo mặc định</option>' +
				'<option value="proxy"' + (mode==='proxy'?' selected':'') + '>Proxy riêng</option>' +
				'<option value="direct"' + (mode==='direct'?' selected':'') + '>Mạng gốc</option>' +
				'<option value="block"' + (mode==='block'?' selected':'') + '>Ngắt mạng</option>' +
			'</select></td>' +
			'<td><select class="vk-select" id="dn_' + macId + '" ' + (mode!=='proxy'?'disabled':'') + '>' + nodeOpts + '</select>' + defHintHtml + '</td>' +
			'<td class="vk-chk-col"><input type="checkbox" id="dks_' + macId + '" ' + (d.kill_switch?'checked':'') + ' title="Khóa kết nối gốc khi đổi hoặc khi Proxy mất kết nối"></td>' +
			'<td class="vk-chk-col"><input type="checkbox" id="dw_' + macId + '" ' + (d.block_webrtc?'checked':'') + ' title="Chặn rò rỉ địa chỉ IP thật qua trình duyệt (WebRTC)"></td>' +
			'<td class="vk-chk-col"><input type="checkbox" id="di_' + macId + '" ' + (d.isolate?'checked':'') + ' title="Không cho thiết bị này nhìn thấy các thiết bị khác trong mạng"></td>' +
			'<td class="vk-chk-col"><input type="checkbox" id="da_' + macId + '" ' + (d.block_admin_ui?'checked':'') + ' title="Chặn thiết bị này mở trang cài đặt router"></td>' +
			'<td style="text-align:center;white-space:nowrap;"><button type="button" class="btn btn-mini btn-primary" onclick="saveDevice(\'' + escHtml(d.mac) + '\',\'' + escHtml(d.hostname) + '\',\'' + escHtml(d.ip) + '\')">Lưu</button></td>' +
		'</tr>');
	}
}

function onDevModeChange(macId) {
	var m = $j('#dm_' + macId).val();
	$j('#dn_' + macId).prop('disabled', m !== 'proxy');
	$j('#ddh_' + macId).toggle(m === 'default');
	if (m === 'proxy' || m === 'default') $j('#dks_' + macId).prop('checked', true);
}

function saveDevice(mac, name, ip) {
	var macId = mac.replace(/:/g, '');
	var mode = $j('#dm_' + macId).val();
	var nodeId = $j('#dn_' + macId).val();
	if (mode === 'proxy' && !nodeId) {
		showToast('Vui lòng chọn 1 máy chủ VPN/Proxy cho ' + name, true);
		return;
	}
	showToast('Đang cập nhật cho ' + name + '...', false);
	apiPost({
		action: 'set_device', mac: mac, name: name, last_ip: ip,
		mode: mode, node_id: nodeId,
		kill_switch: $j('#dks_' + macId).is(':checked'),
		block_webrtc: $j('#dw_' + macId).is(':checked'),
		isolate: $j('#di_' + macId).is(':checked'),
		block_admin_ui: $j('#da_' + macId).is(':checked')
	}, function(res) {
		if (!res || !res.ok) { showToast((res && res.error) ? res.error : 'Áp dụng thất bại', true); return; }
		showToast('Đã áp dụng cho ' + name + ' thành công!', false);
		loadState(true);
	});
}

function addManualDevice() {
	var mac = $j('#m_mac').val().trim().toUpperCase().replace(/-/g, ':');
	var name = $j('#m_name').val().trim() || ('Thiết bị ' + mac);
	if (!/^([0-9A-F]{2}:){5}[0-9A-F]{2}$/.test(mac)) {
		showToast('Địa chỉ MAC không hợp lệ (VD: AA:BB:CC:11:22:33)', true);
		return;
	}
	apiPost({
		action: 'set_device', mac: mac, name: name, mode: 'default',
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
		showToast('Vui lòng chọn máy chủ VPN/Proxy mặc định', true);
		return;
	}
	apiPost(payload, function(res) {
		if (!res || !res.ok) { showToast((res && res.error) ? res.error : 'Lưu cài đặt thất bại', true); return; }
		showToast('Đã lưu và áp dụng cài đặt chung!', false);
		loadState(true);
	});
}

function syncTimeNow() {
	showToast('Đang đồng bộ giờ chuẩn (Mạng / Sóng SIM 4G-5G)...', false);
	apiGet('sync_time', '', function(res) {
		if (!res || !res.ok) {
			showToast((res && res.error) ? res.error : 'Đồng bộ giờ chưa thành công', true);
			return;
		}
		$j('#st_time').text(res.router_time || '');
		var srcTxt = res.source ? (' [' + res.source + ']') : '';
		showToast('Đã cập nhật giờ chuẩn: ' + (res.router_time || '') + srcTxt, false);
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

		var stHtml = '<span class="vk-badge vk-wait">Chưa kiểm tra</span>';
		if (n.status === 'ok') stHtml = '<span class="vk-badge vk-ok">HOẠT ĐỘNG (' + n.latency_ms + ' ms)</span>';
		else if (n.status === 'fail') stHtml = '<span class="vk-badge vk-fail" title="' + escHtml(n.check_err||'') + '">KHÔNG KẾT NỐI</span>';

		var ipInfo = n.exit_ip ? ('<b>' + escHtml(n.exit_ip) + '</b><div class="vk-small">' + escHtml(n.country||'') + (n.isp ? ' - ' + escHtml(n.isp) : '') + '</div>') : '<span class="vk-small">' + escHtml(n.check_err || '-') + '</span>';

		tbody.append('<tr>' +
			'<td><b>' + escHtml(n.name) + '</b><div class="vk-small">' + escHtml(n.host + ':' + n.port) + '</div></td>' +
			'<td><span class="vk-badge vk-proto">' + escHtml(n.protocol) + '</span></td>' +
			'<td>' + stHtml + '</td>' +
			'<td>' + ipInfo + '</td>' +
			'<td style="white-space:nowrap;">' +
				'<button type="button" class="btn btn-mini btn-info" id="chkbtn_' + escHtml(n.id) + '" onclick="checkOneNode(\'' + escHtml(n.id) + '\')">Kiểm tra</button> ' +
				'<button type="button" class="btn btn-mini btn-danger" onclick="deleteNode(\'' + escHtml(n.id) + '\')">Xóa</button>' +
			'</td>' +
		'</tr>');
	}
	if (!shown) {
		tbody.append('<tr><td colspan="5" style="text-align:center;color:#777;">Chưa có máy chủ VPN/Proxy nào. Hãy dán danh sách phía trên hoặc thêm Link đăng ký.</td></tr>');
	}
}

function importBulkNodes() {
	var text = $j('#bulk_text').val();
	if (!text.trim()) { showToast('Vui lòng dán danh sách VPN / Proxy vào ô nhập!', true); return; }
	apiPost({ action: 'import_nodes', text: text, default_raw_proto: $j('#bulk_raw_proto').val() }, function(res) {
		if (!res || !res.ok) { showToast((res && res.error) ? res.error : 'Nhập danh sách thất bại', true); return; }
		$j('#bulk_text').val('');
		showToast('Đã nhập thành công: thêm mới ' + res.added + ', cập nhật ' + res.updated + ' máy chủ!', false);
		loadState(true);
	});
}

function checkOneNode(id) {
	var btn = $j('#chkbtn_' + id);
	btn.prop('disabled', true).text('...');
	apiPost({ action: 'check_node', node_id: id }, function(res) {
		btn.prop('disabled', false).text('Kiểm tra');
		if (!res || !res.ok) { showToast((res && res.error) ? res.error : 'Lỗi kiểm tra', true); return; }
		var n = res.node;
		if (n.status === 'ok') showToast(n.name + ': Hoạt động (' + n.latency_ms + 'ms) - IP: ' + n.exit_ip + ' (' + n.country + ')', false);
		else showToast(n.name + ': Không kết nối được (' + (n.check_err || 'Timeout') + ')', true);
		loadState(true);
	});
}

function checkAllNodes() {
	apiPost({ action: 'check_all' }, function(res) {
		if (!res || !res.ok) { showToast((res && res.error) ? res.error : 'Không thể kiểm tra hàng loạt', true); return; }
		showToast('Đang kiểm tra ' + (res.total || 0) + ' máy chủ...', false);
		loadState(true);
	});
}

function deleteNode(id) {
	apiPost({ action: 'delete_node', node_id: id }, function(res) {
		if (!res || !res.ok) { showToast((res && res.error) ? res.error : 'Không thể xóa', true); return; }
		showToast('Đã xóa máy chủ.', false);
		loadState(true);
	});
}

function clearDeadNodes() {
	apiPost({ action: 'clear_dead_nodes' }, function(res) {
		if (!res || !res.ok) { showToast((res && res.error) ? res.error : 'Lỗi dọn dẹp', true); return; }
		showToast('Đã xóa ' + (res.removed || 0) + ' máy chủ lỗi.', false);
		loadState(true);
	});
}

function renderSubs(subs) {
	var tbody = $j('#tbl_subs tbody');
	tbody.empty();
	if (!subs.length) {
		tbody.append('<tr><td colspan="5" style="text-align:center;color:#777;">Chưa có Link đăng ký nào.</td></tr>');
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
	if (!url) { showToast('Vui lòng nhập đường dẫn Link đăng ký', true); return; }
	showToast('Đang tải danh sách máy chủ từ Link...', false);
	apiPost({ action: 'add_sub', sub_name: name, sub_url: url }, function(res) {
		if (!res || !res.ok) { showToast((res && res.error) ? res.error : 'Tải Link thất bại', true); return; }
		$j('#sub_name').val(''); $j('#sub_url').val('');
		showToast('Đã tải thành công ' + res.count + ' máy chủ!', false);
		loadState(true);
	});
}

function updateSub(id) {
	showToast('Đang cập nhật lại Link...', false);
	apiPost({ action: 'update_sub', sub_id: id }, function(res) {
		if (!res || !res.ok) { showToast((res && res.error) ? res.error : 'Cập nhật thất bại', true); return; }
		showToast('Đã cập nhật: ' + res.count + ' máy chủ!', false);
		loadState(true);
	});
}

function deleteSub(id) {
	apiPost({ action: 'delete_sub', sub_id: id }, function(res) {
		if (!res || !res.ok) { showToast((res && res.error) ? res.error : 'Không thể xóa', true); return; }
		showToast('Đã xóa Link đăng ký.', false);
		loadState(true);
	});
}

function loadLogs() {
	apiGet('logs', '', function(res) {
		if (!res || !res.ok) return;
		$j('#log_app').val(res.app_log || '(Chưa có nhật ký)');
		$j('#log_xray').val(res.xray_log || '(Chưa có nhật ký kết nối)');
	});
}

function vkBoot() {
	try {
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
	} catch(e) {}

	var initTab = 'devices';
	var hash = (location.hash || '').replace('#', '');
	if (hash === 'devices' || hash === 'nodes' || hash === 'subs' || hash === 'logs') {
		initTab = hash;
	} else {
		try {
			var saved = sessionStorage.getItem('vk_tab');
			if (saved === 'devices' || saved === 'nodes' || saved === 'subs' || saved === 'logs') initTab = saved;
		} catch(e) {}
	}
	switchTab(initTab);
	loadState(true);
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
					<ul class="clearfix">
						<li><div id="subMenu" class="accordion"></div></li>
					</ul>
				</div>
			</div>

			<div id="vk_main_col" class="span9">
				<div class="box well grad_colour_dark_blue" style="margin-bottom:0;">
					<h2 class="box_head round_top" style="display:flex;justify-content:space-between;align-items:center;">
						<span>Quản lý VPN &amp; Proxy</span>
						<a id="vk_expand_btn" href="/vkproxy.asp" target="_top" class="btn btn-mini btn-info" style="display:none;margin-right:8px;">Mở toàn màn hình</a>
					</h2>
					<div class="round_bottom" style="padding: 10px;">

						<div id="vk_toast" class="vk-toast"></div>

						<div class="vk-card">
							<table width="100%">
								<tr>
									<td><b>Dịch vụ:</b> <span id="st_service">...</span></td>
									<td><b>Máy chủ:</b> <span id="st_nodes">...</span></td>
									<td><b>Thiết bị:</b> <span id="st_devs">...</span></td>
									<td style="text-align:right;white-space:nowrap;">
										<span id="st_time" class="vk-small" style="font-weight:bold;color:#333;margin-right:4px;"></span>
										<button type="button" class="btn btn-mini" onclick="syncTimeNow()">Đồng bộ giờ</button>
										<button type="button" class="btn btn-mini btn-primary" onclick="loadState()">Làm mới</button>
									</td>
								</tr>
							</table>
						</div>

						<ul class="nav nav-tabs vk-tabs" id="vk_nav">
							<li id="tab_li_devices" class="active"><a href="javascript:void(0)" onclick="switchTab('devices')">1. Thiết bị trong mạng</a></li>
							<li id="tab_li_nodes"><a href="javascript:void(0)" onclick="switchTab('nodes')">2. Danh sách VPN / Proxy</a></li>
							<li id="tab_li_subs"><a href="javascript:void(0)" onclick="switchTab('subs')">3. Link đăng ký (Sub)</a></li>
							<li id="tab_li_logs"><a href="javascript:void(0)" onclick="switchTab('logs')">4. Nhật ký</a></li>
						</ul>

						<!-- TAB 1: DEVICES -->
						<div id="pane_devices" class="vk-pane">
							<div class="vk-card">
								<div style="margin-bottom:6px;">
									<label style="display:inline-block;margin-right:15px;"><input type="checkbox" id="g_enabled"> <b>Bật dịch vụ VPN &amp; Proxy</b></label>
									<label style="display:inline-block;margin-right:15px;"><input type="checkbox" id="g_webrtc"> Chặn WebRTC toàn mạng</label>
									<label style="display:inline-block;margin-right:15px;"><input type="checkbox" id="g_apiso"> Cô lập thiết bị Wi-Fi</label>
								</div>
								<div>
									<b>Mặc định cho thiết bị mới:</b>
									<select id="g_def_mode" class="vk-g-mode" onchange="$j('#g_def_node').toggle($j(this).val()==='proxy')">
										<option value="direct">Mạng gốc (Trực tiếp)</option>
										<option value="proxy">Dùng VPN / Proxy mặc định</option>
										<option value="block">Ngắt mạng</option>
									</select>
									<select id="g_def_node" class="vk-g-select" style="display:none;"></select>
									<button type="button" class="btn btn-small btn-success" onclick="saveGlobal()" style="margin-left:8px;">Lưu cài đặt chung</button>
								</div>
								<div class="vk-small" style="margin-top:6px;">
									* Thiết bị để chế độ <b>"Theo mặc định"</b> sẽ tự động chạy theo tùy chọn phía trên. Thiết bị chọn <b>"Proxy riêng"</b> sẽ chạy độc lập, đổi Proxy không ảnh hưởng máy khác và không lộ IP/DNS gốc.
								</div>
							</div>

							<div class="vk-table-wrap">
								<table class="table table-bordered table-striped vk-table" id="tbl_devices">
									<thead>
										<tr>
											<th>Thiết bị</th>
											<th>Chế độ</th>
											<th>Máy chủ VPN / Proxy</th>
											<th class="vk-chk-col" title="Chặn rò rỉ IP gốc khi chuyển hoặc mất kết nối Proxy">Chống lộ</th>
											<th class="vk-chk-col" title="Chặn rò rỉ IP qua WebRTC">WebRTC</th>
											<th class="vk-chk-col" title="Ngăn thiết bị nhìn thấy nhau trong mạng LAN">Cô lập</th>
											<th class="vk-chk-col" title="Chặn truy cập trang quản trị router">Admin</th>
											<th style="text-align:center;width:46px;">Lưu</th>
										</tr>
									</thead>
									<tbody><tr><td colspan="8" style="text-align:center;color:#777;">Đang tải danh sách thiết bị...</td></tr></tbody>
								</table>
							</div>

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
								<span class="vk-small">(Hỗ trợ VMess, VLESS, Trojan, Shadowsocks, SOCKS5, HTTP, <code>ip:port:user:pass</code>, <code>ip:port</code>)</span>
								<textarea id="bulk_text" rows="4" style="width:98%;margin-top:6px;font-family:monospace;font-size:12px;" placeholder="Dán mỗi dòng 1 đường dẫn VPN hoặc Proxy..."></textarea>
								<div style="margin-top:6px;">
									Loại mặc định cho <code>ip:port</code>:
									<select id="bulk_raw_proto" style="width:95px;margin:0 6px 0 4px;height:26px;">
										<option value="socks5">SOCKS5</option>
										<option value="http">HTTP</option>
									</select>
									<button type="button" class="btn btn-small btn-primary" onclick="importBulkNodes()">Nhập danh sách</button>
									<button type="button" class="btn btn-small btn-info" onclick="checkAllNodes()" style="margin-left:6px;">Kiểm tra tất cả</button>
									<button type="button" class="btn btn-small btn-warning" onclick="clearDeadNodes()" style="margin-left:4px;">Xóa máy chủ lỗi</button>
									<span id="vk_check_status" style="display:none;margin-left:8px;font-weight:bold;color:#2980b9;"></span>
								</div>
							</div>

							<div style="margin-bottom:8px;">
								<input type="text" id="node_filter" placeholder="Tìm nhanh theo tên, loại, IP, quốc gia..." style="width:300px;margin-bottom:0;" onkeyup="if(vkData) renderNodes(vkData.config.nodes||[])">
							</div>

							<div class="vk-table-wrap">
								<table class="table table-bordered table-striped vk-table" id="tbl_nodes">
									<thead>
										<tr>
											<th>Tên / Máy chủ</th>
											<th>Loại</th>
											<th>Trạng thái / Ping</th>
											<th>IP thoát / Quốc gia / Nhà mạng</th>
											<th>Thao tác</th>
										</tr>
									</thead>
									<tbody></tbody>
								</table>
							</div>
						</div>

						<!-- TAB 3: SUBSCRIPTIONS -->
						<div id="pane_subs" class="vk-pane" style="display:none;">
							<div class="vk-card">
								<b>Thêm đường dẫn đăng ký (Link Sub):</b>
								<div style="margin-top:6px;">
									<input type="text" id="sub_name" placeholder="Tên gói" style="width:140px;margin-right:6px;">
									<input type="text" id="sub_url" placeholder="https://..." style="width:340px;margin-right:6px;">
									<button type="button" class="btn btn-small btn-primary" onclick="addSub()">Tải &amp; Lưu</button>
								</div>
							</div>
							<div class="vk-table-wrap">
								<table class="table table-bordered table-striped vk-table" id="tbl_subs">
									<thead>
										<tr><th>Tên gói</th><th>Đường dẫn</th><th>Số máy chủ</th><th>Cập nhật</th><th>Thao tác</th></tr>
									</thead>
									<tbody></tbody>
								</table>
							</div>
						</div>

						<!-- TAB 4: LOGS -->
						<div id="pane_logs" class="vk-pane" style="display:none;">
							<div style="margin-bottom:8px;">
								<button type="button" class="btn btn-small btn-info" onclick="loadLogs()">Tải lại Nhật ký</button>
							</div>
							<b>Nhật ký hoạt động:</b>
							<textarea id="log_app" class="vk-log" readonly></textarea>
							<br><br>
							<b>Nhật ký kết nối:</b>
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
